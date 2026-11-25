package partnership

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// EmailCapabilities states what a provider adapter can actually do. A false
// value is shown to the operator instead of being silently skipped.
type EmailCapabilities struct {
	Send           bool `json:"send"`
	DeliveryStatus bool `json:"delivery_status"`
	ReadReplies    bool `json:"read_replies"`
	OAuth          bool `json:"oauth"`
	DraftCreation  bool `json:"draft_creation"`
}

// EmailAccount is one authorized mailbox. Tokens are stored only in the
// encrypted partnership store and are never serialised into an API response.
type EmailAccount struct {
	Provider      string            `json:"provider"`
	Account       string            `json:"account,omitempty"`
	FromName      string            `json:"from_name,omitempty"`
	AccessToken   string            `json:"access_token,omitempty"`
	RefreshToken  string            `json:"refresh_token,omitempty"`
	Password      string            `json:"password,omitempty"`
	ClientID      string            `json:"client_id,omitempty"`
	ClientSecret  string            `json:"client_secret,omitempty"`
	TokenEndpoint string            `json:"token_endpoint,omitempty"`
	ExpiresAt     *time.Time        `json:"expires_at,omitempty"`
	Scopes        []string          `json:"scopes,omitempty"`
	Settings      map[string]string `json:"settings,omitempty"`
	ConnectedAt   time.Time         `json:"connected_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

// AccountStatus is the safe view of an account: no token, password or client
// secret ever leaves the server.
type AccountStatus struct {
	Provider        string            `json:"provider"`
	Account         string            `json:"account,omitempty"`
	Configured      bool              `json:"configured"`
	HasAccessToken  bool              `json:"has_access_token"`
	HasRefreshToken bool              `json:"has_refresh_token"`
	HasPassword     bool              `json:"has_password"`
	ExpiresAt       *time.Time        `json:"expires_at,omitempty"`
	Scopes          []string          `json:"scopes,omitempty"`
	Settings        map[string]string `json:"settings,omitempty"`
	ConnectedAt     *time.Time        `json:"connected_at,omitempty"`
	UpdatedAt       *time.Time        `json:"updated_at,omitempty"`
	Capabilities    EmailCapabilities `json:"capabilities"`
}

// OutgoingMessage is one message handed to a provider adapter.
type OutgoingMessage struct {
	To      string
	ToName  string
	From    string
	Subject string
	Body    string
}

// SendReceipt is the provider's acknowledgement. Accepted is only true when the
// provider returned a success response.
type SendReceipt struct {
	Provider  string `json:"provider"`
	MessageID string `json:"provider_message_id,omitempty"`
	ThreadID  string `json:"thread_id,omitempty"`
	Accepted  bool   `json:"accepted"`
	Detail    string `json:"detail,omitempty"`
}

// ProviderVerification is the result of a real connection test.
type ProviderVerification struct {
	Provider      string    `json:"provider"`
	Reachable     bool      `json:"reachable"`
	Authenticated bool      `json:"authenticated"`
	Account       string    `json:"account,omitempty"`
	Endpoint      string    `json:"endpoint"`
	LatencyMS     int64     `json:"latency_ms"`
	CheckedAt     time.Time `json:"checked_at"`
	Detail        string    `json:"detail,omitempty"`
}

// EmailProvider is the adapter contract. Adding a provider means implementing
// this interface and registering it; the service, pipeline, limits, duplicate
// protection and audit trail are unchanged.
type EmailProvider interface {
	Name() string
	Capabilities() EmailCapabilities
	// Verify performs a real round trip against the provider and refreshes the
	// account token in place when it can.
	Verify(ctx context.Context, account *EmailAccount) (ProviderVerification, error)
	Send(ctx context.Context, account *EmailAccount, msg OutgoingMessage) (SendReceipt, error)
}

// EmailProviderFactory builds an adapter around an HTTP client.
type EmailProviderFactory func(client *http.Client) EmailProvider

var (
	providerMu       sync.RWMutex
	providerRegistry = map[string]EmailProviderFactory{}
)

// RegisterEmailProvider adds an email integration. Registering the same name
// twice is an error, so an existing adapter is never silently replaced.
func RegisterEmailProvider(name string, factory EmailProviderFactory) error {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || factory == nil {
		return fmt.Errorf("%w: provider name and factory are required", ErrInvalidRequest)
	}
	providerMu.Lock()
	defer providerMu.Unlock()
	if _, exists := providerRegistry[name]; exists {
		return fmt.Errorf("%w: email provider %q is already registered", ErrInvalidRequest, name)
	}
	providerRegistry[name] = factory
	return nil
}

// RegisteredEmailProviders lists every adapter the service can select.
func RegisteredEmailProviders() []string {
	providerMu.RLock()
	defer providerMu.RUnlock()
	out := make([]string, 0, len(providerRegistry))
	for name := range providerRegistry {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func newEmailProvider(name string, client *http.Client) (EmailProvider, bool) {
	providerMu.RLock()
	factory, ok := providerRegistry[strings.ToLower(strings.TrimSpace(name))]
	providerMu.RUnlock()
	if !ok {
		return nil, false
	}
	return factory(client), true
}

// Configured reports whether the account carries a usable credential.
func (a EmailAccount) Configured() bool {
	return strings.TrimSpace(a.AccessToken) != "" || strings.TrimSpace(a.Password) != ""
}

func (a EmailAccount) status(caps EmailCapabilities) AccountStatus {
	status := AccountStatus{
		Provider:        a.Provider,
		Account:         a.Account,
		Configured:      a.AccessToken != "" || a.Password != "",
		HasAccessToken:  strings.TrimSpace(a.AccessToken) != "",
		HasRefreshToken: strings.TrimSpace(a.RefreshToken) != "",
		HasPassword:     strings.TrimSpace(a.Password) != "",
		ExpiresAt:       a.ExpiresAt,
		Scopes:          append([]string(nil), a.Scopes...),
		Capabilities:    caps,
	}
	// Only non-secret connection settings are echoed back.
	safe := map[string]string{}
	for _, key := range []string{"host", "port", "tls", "username"} {
		if v := strings.TrimSpace(a.Settings[key]); v != "" {
			safe[key] = v
		}
	}
	if len(safe) > 0 {
		status.Settings = safe
	}
	if !a.ConnectedAt.IsZero() {
		connected := a.ConnectedAt
		status.ConnectedAt = &connected
	}
	if !a.UpdatedAt.IsZero() {
		updated := a.UpdatedAt
		status.UpdatedAt = &updated
	}
	return status
}

func redactAccount(text string, account *EmailAccount) string {
	if account == nil {
		return text
	}
	for _, secret := range []string{account.AccessToken, account.RefreshToken, account.Password, account.ClientSecret} {
		if len(secret) >= 4 {
			text = strings.ReplaceAll(text, secret, "«redacted»")
		}
	}
	return text
}

func readCapped(body io.Reader, limit int64) string {
	raw, _ := io.ReadAll(io.LimitReader(body, limit))
	return strings.TrimSpace(string(raw))
}

// providerHTTPError maps a non-2xx provider response onto a module error kind
// without leaking the credential the request carried.
func providerHTTPError(provider string, status int, detail string, account *EmailAccount) error {
	detail = redactAccount(detail, account)
	if len(detail) > 300 {
		detail = detail[:300] + "…"
	}
	switch status {
	case http.StatusUnauthorized:
		return fmt.Errorf("%w: %s rejected the credential (HTTP 401): %s", ErrAuthFailed, provider, detail)
	case http.StatusForbidden:
		return fmt.Errorf("%w: %s refused the request (HTTP 403, check the authorized scopes): %s", ErrProviderFailed, provider, detail)
	case http.StatusTooManyRequests:
		return fmt.Errorf("%w: %s rate limited the request (HTTP 429): %s", ErrProviderFailed, provider, detail)
	default:
		return fmt.Errorf("%w: %s returned HTTP %d: %s", ErrProviderFailed, provider, status, detail)
	}
}

// ensureOAuthToken returns a usable bearer token, refreshing it when the stored
// expiry has passed. It mutates the account so the caller can persist the fresh
// token in the encrypted store.
func ensureOAuthToken(ctx context.Context, client *http.Client, account *EmailAccount, provider, defaultEndpoint string) error {
	if account == nil {
		return fmt.Errorf("%w: %s account is missing", ErrProviderMissing, provider)
	}
	token := strings.TrimSpace(account.AccessToken)
	if token != "" && (account.ExpiresAt == nil || time.Now().Before(account.ExpiresAt.Add(-60*time.Second))) {
		return nil
	}
	if strings.TrimSpace(account.RefreshToken) == "" {
		if token != "" && account.ExpiresAt == nil {
			return nil
		}
		if token != "" {
			return fmt.Errorf("%w: %s access token expired and no refresh token is stored; supply a fresh access token", ErrAuthFailed, provider)
		}
		return fmt.Errorf("%w: %s account has no OAuth access token; authorize the mailbox and store the token", ErrAuthFailed, provider)
	}
	endpoint := strings.TrimSpace(account.TokenEndpoint)
	if endpoint == "" {
		endpoint = defaultEndpoint
	}
	if strings.TrimSpace(account.ClientID) == "" {
		return fmt.Errorf("%w: refreshing %s requires the OAuth client_id that authorized the mailbox", ErrAuthFailed, provider)
	}

	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", account.RefreshToken)
	form.Set("client_id", account.ClientID)
	if account.ClientSecret != "" {
		form.Set("client_secret", account.ClientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("%w: build %s token request: %v", ErrInvalidRequest, provider, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %s token endpoint unreachable: %v", ErrProviderFailed, provider, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return providerHTTPError(provider, resp.StatusCode, readCapped(resp.Body, 8<<10), account)
	}
	var payload struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Scope        string `json:"scope"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&payload); err != nil {
		return fmt.Errorf("%w: %s token response was not JSON: %v", ErrProviderFailed, provider, err)
	}
	if strings.TrimSpace(payload.AccessToken) == "" {
		return fmt.Errorf("%w: %s token endpoint returned no access_token", ErrAuthFailed, provider)
	}
	account.AccessToken = payload.AccessToken
	if payload.RefreshToken != "" {
		account.RefreshToken = payload.RefreshToken
	}
	if payload.ExpiresIn > 0 {
		expiry := time.Now().Add(time.Duration(payload.ExpiresIn) * time.Second)
		account.ExpiresAt = &expiry
	}
	if payload.Scope != "" {
		account.Scopes = strings.Fields(payload.Scope)
	}
	return nil
}

// providerRequest performs an authenticated JSON request for an HTTP provider.
func providerRequest(
	ctx context.Context,
	client *http.Client,
	provider, endpoint, bearer string,
	body []byte,
	account *EmailAccount,
) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		reader = strings.NewReader(string(body))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, reader)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: build %s request: %v", ErrInvalidRequest, provider, err)
	}
	if body == nil {
		req.Method = http.MethodGet
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %s unreachable: %v", ErrProviderFailed, provider, err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return payload, resp.StatusCode, providerHTTPError(provider, resp.StatusCode, strings.TrimSpace(string(payload)), account)
	}
	return payload, resp.StatusCode, nil
}

func init() {
	_ = RegisterEmailProvider("gmail", func(client *http.Client) EmailProvider {
		return newGmailProvider(client)
	})
	_ = RegisterEmailProvider("outlook", func(client *http.Client) EmailProvider {
		return newOutlookProvider(client)
	})
	_ = RegisterEmailProvider("smtp", func(client *http.Client) EmailProvider {
		return newSMTPProvider()
	})
}
