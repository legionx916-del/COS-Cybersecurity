package partnership

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGmailAdapterVerifiesAndSends(t *testing.T) {
	var (
		profileCalls int
		sendCalls    int
		rawMessage   string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer ya29.test-token" {
			t.Errorf("authorization = %q", got)
		}
		switch r.URL.Path {
		case "/gmail/v1/users/me/profile":
			profileCalls++
			if r.Method != http.MethodGet {
				t.Errorf("profile method = %s", r.Method)
			}
			fmt.Fprint(w, `{"emailAddress":"owner@gmail.example","messagesTotal":42}`)
		case "/gmail/v1/users/me/messages/send":
			sendCalls++
			var body struct {
				Raw string `json:"raw"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode send body: %v", err)
			}
			decoded, err := base64.RawURLEncoding.DecodeString(body.Raw)
			if err != nil {
				t.Errorf("raw message is not base64url: %v", err)
			}
			rawMessage = string(decoded)
			fmt.Fprint(w, `{"id":"18c1a2","threadId":"th-9"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	provider := newGmailProvider(server.Client())
	provider.baseURL = server.URL
	account := &EmailAccount{Provider: "gmail", Account: "owner@gmail.example", AccessToken: "ya29.test-token"}

	verification, err := provider.Verify(context.Background(), account)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !verification.Reachable || !verification.Authenticated || profileCalls != 1 {
		t.Fatalf("verification = %+v calls=%d", verification, profileCalls)
	}

	receipt, err := provider.Send(context.Background(), account, OutgoingMessage{
		To:      "dana@acme.example",
		ToName:  "Dana Lee",
		Subject: "Partnership introduction",
		Body:    "Hello Dana,\n\nOne paragraph.\n\nReply \"unsubscribe\" to stop.",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if !receipt.Accepted || receipt.MessageID != "18c1a2" || sendCalls != 1 {
		t.Fatalf("receipt = %+v calls=%d", receipt, sendCalls)
	}
	for _, want := range []string{"To: Dana Lee <dana@acme.example>", "From: owner@gmail.example", "Subject: Partnership introduction", "unsubscribe"} {
		if !strings.Contains(rawMessage, want) {
			t.Fatalf("raw message is missing %q:\n%s", want, rawMessage)
		}
	}
}

func TestGmailAdapterRejectsAnUnauthorizedMailbox(t *testing.T) {
	provider := newGmailProvider(http.DefaultClient)
	account := &EmailAccount{Provider: "gmail", Account: "owner@gmail.example"}
	if _, err := provider.Verify(context.Background(), account); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("verify without a token = %v, want ErrAuthFailed", err)
	}
}

func TestOutlookAdapterVerifiesAndSends(t *testing.T) {
	var (
		verifyPath string
		sendBody   map[string]any
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer graph-token" {
			t.Errorf("authorization = %q", got)
		}
		switch r.URL.Path {
		case "/v1.0/me":
			verifyPath = r.URL.Query().Get("$select")
			fmt.Fprint(w, `{"mail":"owner@outlook.example","userPrincipalName":"owner@outlook.example","displayName":"Owner"}`)
		case "/v1.0/me/sendMail":
			if err := json.NewDecoder(r.Body).Decode(&sendBody); err != nil {
				t.Errorf("decode send body: %v", err)
			}
			w.WriteHeader(http.StatusAccepted)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	provider := newOutlookProvider(server.Client())
	provider.baseURL = server.URL
	account := &EmailAccount{Provider: "outlook", Account: "owner@outlook.example", AccessToken: "graph-token"}

	verification, err := provider.Verify(context.Background(), account)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !verification.Authenticated || verifyPath == "" {
		t.Fatalf("verification = %+v select=%q", verification, verifyPath)
	}

	receipt, err := provider.Send(context.Background(), account, OutgoingMessage{
		To:      "dana@acme.example",
		ToName:  "Dana Lee",
		Subject: "Partnership introduction",
		Body:    "Hello Dana,\n\nReply \"unsubscribe\" to stop.",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if !receipt.Accepted {
		t.Fatalf("receipt = %+v", receipt)
	}
	message, ok := sendBody["message"].(map[string]any)
	if !ok {
		t.Fatalf("send body = %+v", sendBody)
	}
	recipients, ok := message["toRecipients"].([]any)
	if !ok || len(recipients) != 1 {
		t.Fatalf("recipients = %+v", message["toRecipients"])
	}
	address := recipients[0].(map[string]any)["emailAddress"].(map[string]any)["address"]
	if address != "dana@acme.example" {
		t.Fatalf("recipient = %v", address)
	}
	if sendBody["saveToSentItems"] != true {
		t.Fatal("saveToSentItems was not requested")
	}
}

// startSMTPSink runs a real SMTP server on loopback and records the messages it
// accepts, so the SMTP adapter is tested against a protocol peer rather than a
// mock.
func startSMTPSink(t *testing.T) (string, func() []string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	var (
		mu       sync.Mutex
		messages []string
	)
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				reader := bufio.NewReader(conn)
				write := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
				write("220 localhost ESMTP ISI test sink")
				inData := false
				var data strings.Builder
				for {
					line, readErr := reader.ReadString('\n')
					if readErr != nil {
						return
					}
					line = strings.TrimRight(line, "\r\n")
					if inData {
						if line == "." {
							inData = false
							mu.Lock()
							messages = append(messages, data.String())
							mu.Unlock()
							data.Reset()
							write("250 2.0.0 queued")
							continue
						}
						data.WriteString(line + "\n")
						continue
					}
					upper := strings.ToUpper(line)
					switch {
					case strings.HasPrefix(upper, "EHLO"):
						write("250-localhost")
						write("250-8BITMIME")
						write("250 SIZE 10485760")
					case strings.HasPrefix(upper, "HELO"):
						write("250 localhost")
					case strings.HasPrefix(upper, "MAIL FROM"):
						write("250 2.1.0 OK")
					case strings.HasPrefix(upper, "RCPT TO"):
						write("250 2.1.5 OK")
					case strings.HasPrefix(upper, "DATA"):
						write("354 End data with <CR><LF>.<CR><LF>")
						inData = true
					case strings.HasPrefix(upper, "QUIT"):
						write("221 2.0.0 Bye")
						return
					default:
						write("250 OK")
					}
				}
			}(conn)
		}
	}()
	t.Cleanup(func() { _ = listener.Close() })
	collect := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), messages...)
	}
	return listener.Addr().String(), collect
}

func TestSMTPAdapterDeliversToARealRelay(t *testing.T) {
	addr, messages := startSMTPSink(t)
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	provider := newSMTPProvider()
	account := &EmailAccount{
		Provider: "smtp",
		Account:  "owner@isi.example",
		Settings: map[string]string{"host": host, "port": port, "tls": "none"},
	}

	verification, err := provider.Verify(context.Background(), account)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !verification.Reachable || verification.Authenticated {
		t.Fatalf("verification = %+v", verification)
	}

	receipt, err := provider.Send(context.Background(), account, OutgoingMessage{
		To:      "dana@acme.example",
		ToName:  "Dana Lee",
		Subject: "SMTP integration test",
		Body:    "Hello Dana,\n\nReply \"unsubscribe\" to stop.",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if !receipt.Accepted {
		t.Fatalf("receipt = %+v", receipt)
	}

	delivered := messages()
	if len(delivered) != 1 {
		t.Fatalf("sink received %d messages, want 1", len(delivered))
	}
	for _, want := range []string{"To: Dana Lee <dana@acme.example>", "Subject: SMTP integration test", "unsubscribe"} {
		if !strings.Contains(delivered[0], want) {
			t.Fatalf("delivered message is missing %q:\n%s", want, delivered[0])
		}
	}
}

func TestSMTPRefusesPlaintextForANonLoopbackRelay(t *testing.T) {
	provider := newSMTPProvider()
	account := &EmailAccount{
		Provider: "smtp",
		Account:  "owner@isi.example",
		Settings: map[string]string{"host": "smtp.example.com", "port": "587", "tls": "none"},
	}
	_, err := provider.Send(context.Background(), account, OutgoingMessage{
		To:      "dana@acme.example",
		Subject: "should not leave",
		Body:    "unsubscribe",
	})
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("plaintext relay = %v, want ErrInvalidRequest", err)
	}
}

func TestRefreshTokenRotationUpdatesTheAccount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "refresh-1" {
			t.Errorf("form = %v", r.Form)
		}
		fmt.Fprint(w, `{"access_token":"ya29.fresh","expires_in":3600,"refresh_token":"refresh-2"}`)
	}))
	defer server.Close()

	expired := time.Now().Add(-time.Minute)
	account := &EmailAccount{
		Provider:      "gmail",
		Account:       "owner@gmail.example",
		AccessToken:   "ya29.stale",
		RefreshToken:  "refresh-1",
		ClientID:      "client-id",
		TokenEndpoint: server.URL,
		ExpiresAt:     &expired,
	}
	if err := ensureOAuthToken(context.Background(), server.Client(), account, "gmail", server.URL); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if account.AccessToken != "ya29.fresh" || account.RefreshToken != "refresh-2" || account.ExpiresAt == nil {
		t.Fatalf("account after refresh = %+v", *account)
	}
}
