package partnership

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// smtpProvider sends through an authorized SMTP relay. It exists because many
// organizations authorize mail this way instead of OAuth; the same approval,
// suppression and audit rules apply.
type smtpProvider struct {
	dialer net.Dialer
}

func newSMTPProvider() *smtpProvider {
	return &smtpProvider{dialer: net.Dialer{Timeout: 10 * time.Second}}
}

func (s *smtpProvider) Name() string { return "smtp" }

func (s *smtpProvider) Capabilities() EmailCapabilities {
	return EmailCapabilities{Send: true}
}

func isLoopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// session opens, negotiates TLS and authenticates. Plaintext is refused for any
// non-loopback relay so a misconfiguration cannot silently send credentials or
// mail in the clear.
func (s *smtpProvider) session(ctx context.Context, account *EmailAccount) (*smtp.Client, string, bool, error) {
	host := strings.TrimSpace(account.Settings["host"])
	if host == "" {
		return nil, "", false, fmt.Errorf("%w: smtp account is missing settings.host", ErrProviderMissing)
	}
	port := strings.TrimSpace(account.Settings["port"])
	if port == "" {
		port = "587"
	}
	mode := strings.ToLower(strings.TrimSpace(account.Settings["tls"]))
	if mode == "" {
		mode = "starttls"
	}
	if mode != "starttls" && mode != "tls" && mode != "none" {
		return nil, "", false, fmt.Errorf("%w: smtp tls must be starttls, tls or none", ErrInvalidRequest)
	}
	if mode == "none" && !isLoopbackHost(host) {
		return nil, "", false, fmt.Errorf("%w: plaintext SMTP is only allowed for a loopback relay", ErrInvalidRequest)
	}

	addr := net.JoinHostPort(host, port)
	dialer := s.dialer
	if deadline, ok := ctx.Deadline(); ok {
		dialer.Deadline = deadline
	}

	var (
		conn net.Conn
		err  error
	)
	tlsConfig := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if mode == "tls" {
		conn, err = tls.DialWithDialer(&dialer, "tcp", addr, tlsConfig)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, addr, false, fmt.Errorf("%w: smtp %s unreachable: %v", ErrProviderFailed, addr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return nil, addr, false, fmt.Errorf("%w: smtp greeting from %s failed: %v", ErrProviderFailed, addr, err)
	}
	if err := client.Hello("isi.local"); err != nil {
		_ = client.Close()
		return nil, addr, false, fmt.Errorf("%w: smtp EHLO to %s failed: %v", ErrProviderFailed, addr, err)
	}
	if mode == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsConfig); err != nil {
				_ = client.Close()
				return nil, addr, false, fmt.Errorf("%w: smtp STARTTLS failed: %v", ErrProviderFailed, err)
			}
		} else if !isLoopbackHost(host) {
			_ = client.Close()
			return nil, addr, false, fmt.Errorf("%w: smtp server did not offer STARTTLS; refusing to continue in clear text", ErrProviderFailed)
		}
	}

	authenticated := false
	username := strings.TrimSpace(account.Settings["username"])
	if username != "" {
		auth := smtp.PlainAuth("", username, account.Password, host)
		if err := client.Auth(auth); err != nil {
			_ = client.Close()
			return nil, addr, false, fmt.Errorf("%w: smtp authentication for %q failed: %v", ErrAuthFailed, username, err)
		}
		authenticated = true
	}
	return client, addr, authenticated, nil
}

func (s *smtpProvider) Verify(ctx context.Context, account *EmailAccount) (ProviderVerification, error) {
	start := time.Now()
	verification := ProviderVerification{Provider: s.Name(), CheckedAt: start.UTC()}
	client, addr, authenticated, err := s.session(ctx, account)
	verification.Endpoint = "smtp://" + addr
	verification.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		return verification, err
	}
	defer client.Close()
	verification.Reachable = true
	verification.Authenticated = authenticated
	verification.Account = account.Account
	switch {
	case authenticated:
		verification.Detail = "SMTP AUTH accepted"
	case isLoopbackHost(account.Settings["host"]):
		verification.Detail = "loopback relay accepted an unauthenticated session (no AUTH configured)"
	default:
		verification.Detail = "relay accepted the session but no AUTH was configured"
	}
	_ = client.Quit()
	return verification, nil
}

func (s *smtpProvider) Send(ctx context.Context, account *EmailAccount, msg OutgoingMessage) (SendReceipt, error) {
	receipt := SendReceipt{Provider: s.Name()}
	from, err := senderAddress(account)
	if err != nil {
		return receipt, err
	}
	msg.From = from
	raw, err := buildRFC822(msg)
	if err != nil {
		return receipt, err
	}
	client, addr, _, err := s.session(ctx, account)
	if err != nil {
		return receipt, err
	}
	defer client.Close()

	if err := client.Mail(from); err != nil {
		return receipt, fmt.Errorf("%w: smtp MAIL FROM rejected: %v", ErrProviderFailed, err)
	}
	if err := client.Rcpt(msg.To); err != nil {
		return receipt, fmt.Errorf("%w: smtp RCPT TO rejected: %v", ErrProviderFailed, err)
	}
	writer, err := client.Data()
	if err != nil {
		return receipt, fmt.Errorf("%w: smtp DATA rejected: %v", ErrProviderFailed, err)
	}
	if _, err := writer.Write(raw); err != nil {
		_ = writer.Close()
		return receipt, fmt.Errorf("%w: smtp body write failed: %v", ErrProviderFailed, err)
	}
	if err := writer.Close(); err != nil {
		return receipt, fmt.Errorf("%w: smtp delivery rejected: %v", ErrProviderFailed, err)
	}
	_ = client.Quit()

	receipt.Accepted = true
	receipt.Detail = "accepted by the SMTP relay at " + addr
	return receipt, nil
}
