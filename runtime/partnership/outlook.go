package partnership

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const defaultMicrosoftTokenEndpoint = "https://login.microsoftonline.com/common/oauth2/v2.0/token"

// outlookProvider sends mail through Microsoft Graph using a delegated OAuth
// token for the mailbox owner (Mail.Send).
type outlookProvider struct {
	client  *http.Client
	baseURL string
}

func newOutlookProvider(client *http.Client) *outlookProvider {
	return &outlookProvider{client: client, baseURL: "https://graph.microsoft.com"}
}

func (o *outlookProvider) Name() string { return "outlook" }

func (o *outlookProvider) Capabilities() EmailCapabilities {
	return EmailCapabilities{Send: true, OAuth: true}
}

func (o *outlookProvider) Verify(ctx context.Context, account *EmailAccount) (ProviderVerification, error) {
	start := time.Now()
	verification := ProviderVerification{
		Provider:  o.Name(),
		Endpoint:  o.baseURL + "/v1.0/me",
		CheckedAt: start.UTC(),
	}
	if err := ensureOAuthToken(ctx, o.client, account, o.Name(), defaultMicrosoftTokenEndpoint); err != nil {
		verification.LatencyMS = time.Since(start).Milliseconds()
		return verification, err
	}
	payload, _, err := providerRequest(ctx, o.client, o.Name(), verification.Endpoint+"?$select=mail,userPrincipalName,displayName", account.AccessToken, nil, account)
	verification.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		return verification, err
	}
	var profile struct {
		Mail              string `json:"mail"`
		UserPrincipalName string `json:"userPrincipalName"`
		DisplayName       string `json:"displayName"`
	}
	if err := json.Unmarshal(payload, &profile); err != nil {
		return verification, fmt.Errorf("%w: graph profile response was not JSON: %v", ErrProviderFailed, err)
	}
	address := profile.Mail
	if strings.TrimSpace(address) == "" {
		address = profile.UserPrincipalName
	}
	verification.Reachable = true
	verification.Authenticated = true
	verification.Account = address
	verification.Detail = strings.TrimSpace(profile.DisplayName)
	if account.Account == "" {
		account.Account = address
	} else if address != "" && !strings.EqualFold(account.Account, address) {
		verification.Detail = fmt.Sprintf("authorized mailbox %s differs from the configured account %s", address, account.Account)
	}
	return verification, nil
}

func (o *outlookProvider) Send(ctx context.Context, account *EmailAccount, msg OutgoingMessage) (SendReceipt, error) {
	receipt := SendReceipt{Provider: o.Name()}
	if err := ensureOAuthToken(ctx, o.client, account, o.Name(), defaultMicrosoftTokenEndpoint); err != nil {
		return receipt, err
	}
	if _, err := senderAddress(account); err != nil {
		return receipt, err
	}
	to, err := sanitizeHeader(msg.To)
	if err != nil {
		return receipt, err
	}
	if !validEmail(to) {
		return receipt, fmt.Errorf("%w: recipient %q is not a valid address", ErrInvalidRequest, to)
	}
	subject, err := sanitizeHeader(msg.Subject)
	if err != nil {
		return receipt, err
	}
	payload := map[string]any{
		"message": map[string]any{
			"subject": subject,
			"body":    map[string]string{"contentType": "Text", "content": msg.Body},
			"toRecipients": []map[string]any{
				{"emailAddress": map[string]string{"address": to, "name": msg.ToName}},
			},
		},
		"saveToSentItems": true,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return receipt, err
	}
	endpoint := o.baseURL + "/v1.0/me/sendMail"
	raw, _, err := providerRequest(ctx, o.client, o.Name(), endpoint, account.AccessToken, body, account)
	if err != nil {
		return receipt, err
	}
	receipt.Accepted = true
	receipt.Detail = "accepted by Microsoft Graph"
	// Graph returns 202 with an empty body; the request id is the only delivery
	// correlation it offers, so it is reported instead of inventing a message id.
	if id := strings.TrimSpace(string(raw)); id != "" && len(id) < 200 {
		receipt.MessageID = id
	}
	return receipt, nil
}
