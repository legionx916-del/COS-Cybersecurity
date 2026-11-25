package partnership

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"mime"
	"strings"
	"time"
)

// senderAddress validates the mailbox the message is sent from.
func senderAddress(account *EmailAccount) (string, error) {
	if account == nil || strings.TrimSpace(account.Account) == "" {
		return "", fmt.Errorf("%w: the email account has no sender address", ErrProviderMissing)
	}
	address := strings.TrimSpace(account.Account)
	if !validEmail(address) {
		return "", fmt.Errorf("%w: sender address %q is not a valid email", ErrInvalidRequest, address)
	}
	return address, nil
}

func sanitizeHeader(value string) (string, error) {
	if strings.ContainsAny(value, "\r\n") {
		return "", fmt.Errorf("%w: header values must not contain newlines", ErrInvalidRequest)
	}
	return strings.TrimSpace(value), nil
}

// buildRFC822 renders a plain-text message. Header values are validated so a
// draft body can never inject an extra recipient or header.
func buildRFC822(msg OutgoingMessage) ([]byte, error) {
	to, err := sanitizeHeader(msg.To)
	if err != nil {
		return nil, err
	}
	if !validEmail(to) {
		return nil, fmt.Errorf("%w: recipient %q is not a valid address", ErrInvalidRequest, to)
	}
	from, err := sanitizeHeader(msg.From)
	if err != nil {
		return nil, err
	}
	if !validEmail(from) {
		return nil, fmt.Errorf("%w: sender %q is not a valid address", ErrInvalidRequest, from)
	}
	subject, err := sanitizeHeader(msg.Subject)
	if err != nil {
		return nil, err
	}
	if subject == "" {
		return nil, fmt.Errorf("%w: subject is required", ErrInvalidRequest)
	}

	nonce := make([]byte, 8)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}

	var b strings.Builder
	if name := strings.TrimSpace(msg.ToName); name != "" {
		safeName, nameErr := sanitizeHeader(name)
		if nameErr != nil {
			return nil, nameErr
		}
		b.WriteString("To: " + mime.QEncoding.Encode("utf-8", safeName) + " <" + to + ">\r\n")
	} else {
		b.WriteString("To: " + to + "\r\n")
	}
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	b.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Message-ID: <" + hex.EncodeToString(nonce) + "@" + domainOfEmail(from) + ">\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("\r\n")
	body := strings.ReplaceAll(msg.Body, "\r\n", "\n")
	b.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	return []byte(b.String()), nil
}
