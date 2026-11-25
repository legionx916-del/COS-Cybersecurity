package partnership

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const defaultGoogleTokenEndpoint = "https://oauth2.googleapis.com/token"

// gmailProvider sends mail through the Gmail API using an OAuth token that the
// mailbox owner authorized. It never asks for or stores the account password.
type gmailProvider struct {
	client  *http.Client
	baseURL string
}

func newGmailProvider(client *http.Client) *gmailProvider {
	return &gmailProvider{client: client, baseURL: "https://gmail.googleapis.com"}
}

func (g *gmailProvider) Name() string { return "gmail" }

func (g *gmailProvider) Capabilities() EmailCapabilities {
	return EmailCapabilities{Send: true, OAuth: true}
}

func (g *gmailProvider) Verify(ctx context.Context, account *EmailAccount) (ProviderVerification, error) {
	start := time.Now()
	verification := ProviderVerification{
		Provider:  g.Name(),
		Endpoint:  g.baseURL + "/gmail/v1/users/me/profile",
		CheckedAt: start.UTC(),
	}
	if err := ensureOAuthToken(ctx, g.client, account, g.Name(), defaultGoogleTokenEndpoint); err != nil {
		verification.LatencyMS = time.Since(start).Milliseconds()
		return verification, err
	}
	payload, _, err := providerRequest(ctx, g.client, g.Name(), verification.Endpoint, account.AccessToken, nil, account)
	verification.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		return verification, err
	}
	var profile struct {
		EmailAddress  string `json:"emailAddress"`
		MessagesTotal int    `json:"messagesTotal"`
	}
	if err := json.Unmarshal(payload, &profile); err != nil {
		return verification, fmt.Errorf("%w: gmail profile response was not JSON: %v", ErrProviderFailed, err)
	}
	verification.Reachable = true
	verification.Authenticated = true
	verification.Account = profile.EmailAddress
	if account.Account == "" {
		account.Account = profile.EmailAddress
	} else if !strings.EqualFold(account.Account, profile.EmailAddress) {
		verification.Detail = fmt.Sprintf("authorized mailbox %s differs from the configured account %s", profile.EmailAddress, account.Account)
	}
	return verification, nil
}

func (g *gmailProvider) Send(ctx context.Context, account *EmailAccount, msg OutgoingMessage) (SendReceipt, error) {
	receipt := SendReceipt{Provider: g.Name()}
	if err := ensureOAuthToken(ctx, g.client, account, g.Name(), defaultGoogleTokenEndpoint); err != nil {
		return receipt, err
	}
	from, err := senderAddress(account)
	if err != nil {
		return receipt, err
	}
	msg.From = from
	raw, err := buildRFC822(msg)
	if err != nil {
		return receipt, err
	}
	body, err := json.Marshal(map[string]string{"raw": base64.RawURLEncoding.EncodeToString(raw)})
	if err != nil {
		return receipt, err
	}
	endpoint := g.baseURL + "/gmail/v1/users/me/messages/send"
	payload, _, err := providerRequest(ctx, g.client, g.Name(), endpoint, account.AccessToken, body, account)
	if err != nil {
		return receipt, err
	}
	var sent struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	}
	if err := json.Unmarshal(payload, &sent); err != nil {
		return receipt, fmt.Errorf("%w: gmail send response was not JSON: %v", ErrProviderFailed, err)
	}
	if strings.TrimSpace(sent.ID) == "" {
		return receipt, fmt.Errorf("%w: gmail accepted the request but returned no message id, so delivery is unproven", ErrProviderFailed)
	}
	receipt.MessageID = sent.ID
	receipt.ThreadID = sent.ThreadID
	receipt.Accepted = true
	receipt.Detail = "accepted by the Gmail API"
	return receipt, nil
}
