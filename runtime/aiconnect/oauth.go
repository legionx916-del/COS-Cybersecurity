package aiconnect

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// oauthOpenAIAdapter obtains a delegated access token and then uses the
// OpenAI-compatible chat contract against the resource endpoint. No separate API
// key is involved: the user registers an OAuth client and authorises the app.
//
// Implemented grants: refresh_token and client_credentials. The interactive
// authorization-code/PKCE and device-code flows are declared as documented
// limitations so no caller believes they work.
type oauthOpenAIAdapter struct {
	wire
	resource *openAIAdapter
}

func (a *oauthOpenAIAdapter) Protocol() string { return ProtocolOAuthOpenAI }

type oauthTokenResponse struct {
	AccessToken      string `json:"access_token"`
	TokenType        string `json:"token_type"`
	ExpiresIn        int    `json:"expires_in"`
	RefreshToken     string `json:"refresh_token"`
	Scope            string `json:"scope"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func (a *oauthOpenAIAdapter) Prepare(ctx context.Context, p *Profile, c *Credential) (*Credential, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	if c == nil || len(c.Values) == 0 {
		return nil, fmt.Errorf("%w: OAuth credentials are not configured (client_id + refresh_token, or client_credentials)", ErrAuthFailed)
	}
	merged := c.Clone()

	if merged.value(FieldAccessToken) != "" && merged.value(FieldRefreshToken) == "" {
		return merged, nil // static delegated token supplied by the operator
	}

	tokenURL := merged.value(FieldTokenURL)
	if tokenURL == "" {
		return nil, fmt.Errorf("%w: credential field %q is required for the OAuth grant", ErrAuthFailed, FieldTokenURL)
	}

	form := url.Values{}
	switch {
	case merged.value(FieldRefreshToken) != "":
		form.Set("grant_type", "refresh_token")
		form.Set("refresh_token", merged.value(FieldRefreshToken))
	case merged.value(FieldClientID) != "" && merged.value(FieldClientSecret) != "":
		form.Set("grant_type", "client_credentials")
	default:
		return nil, fmt.Errorf("%w: provide a refresh_token, or client_id + client_secret for client_credentials", ErrAuthFailed)
	}
	if scope := merged.value(FieldScope); scope != "" {
		form.Set("scope", scope)
	}
	// Public clients (no secret) identify themselves in the body; confidential
	// clients use HTTP Basic auth instead.
	usesBasicAuth := merged.value(FieldClientSecret) != ""
	if !usesBasicAuth && merged.value(FieldClientID) != "" {
		form.Set("client_id", merged.value(FieldClientID))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("%w: build token request: %v", ErrInvalidRequest, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if usesBasicAuth {
		req.SetBasicAuth(merged.value(FieldClientID), merged.value(FieldClientSecret))
	}

	resp, err := a.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: token endpoint unreachable: %v", ErrUnavailable, scrubURL(err.Error()))
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	var token oauthTokenResponse
	_ = json.Unmarshal(body, &token)

	if resp.StatusCode < 200 || resp.StatusCode > 299 || token.Error != "" {
		return nil, oauthError(resp.StatusCode, token)
	}
	if token.AccessToken == "" {
		return nil, fmt.Errorf("%w: token endpoint returned no access_token", ErrAuthFailed)
	}

	merged.Values[FieldAccessToken] = token.AccessToken
	if token.RefreshToken != "" {
		merged.Values[FieldRefreshToken] = token.RefreshToken
	}
	merged.UpdatedAt = time.Now().UTC()
	return merged, nil
}

func oauthError(status int, token oauthTokenResponse) error {
	detail := firstNonEmpty(token.ErrorDescription, token.Error, fmt.Sprintf("HTTP %d", status))
	switch token.Error {
	case "invalid_client", "invalid_grant", "unauthorized_client", "access_denied":
		return fmt.Errorf("%w: %s", ErrAuthFailed, detail)
	case "invalid_scope", "insufficient_scope":
		return fmt.Errorf("%w: %s", ErrPermissionDenied, detail)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return fmt.Errorf("%w: %s", ErrAuthFailed, detail)
	}
	return fmt.Errorf("%w: token exchange failed: %s", ErrUnavailable, detail)
}

func (a *oauthOpenAIAdapter) Probe(ctx context.Context, p *Profile, c *Credential) (*Discovery, error) {
	return a.resource.Probe(ctx, p, c)
}

func (a *oauthOpenAIAdapter) Verify(ctx context.Context, p *Profile, c *Credential) (*Verification, error) {
	return a.resource.Verify(ctx, p, c)
}

func (a *oauthOpenAIAdapter) Execute(ctx context.Context, p *Profile, c *Credential, req Request) (*Response, error) {
	return a.resource.Execute(ctx, p, c, req)
}

func (a *oauthOpenAIAdapter) Stream(ctx context.Context, p *Profile, c *Credential, req Request, emit func(Delta) error) error {
	return a.resource.Stream(ctx, p, c, req, emit)
}
