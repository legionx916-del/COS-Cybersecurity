package aiconnect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Engine-level error kinds. Adapters must return one of these (wrapped) so the
// engine can map failures onto lifecycle states rather than guessing.
var (
	ErrAuthFailed       = errors.New("authentication failed")
	ErrPermissionDenied = errors.New("permission denied")
	ErrUnavailable      = errors.New("endpoint unavailable")
	ErrUnsupported      = errors.New("unsupported by this connection type")
	ErrRateLimited      = errors.New("rate limited")
	ErrNotConnected     = errors.New("profile is not connected")
	ErrInvalidRequest   = errors.New("invalid request")
	ErrEndpointMissing  = errors.New("endpoint not configured")
	ErrCanceled         = errors.New("request canceled")
)

type statusError struct {
	Code   int
	Detail string
	kind   error
}

func (e *statusError) Error() string {
	detail := strings.TrimSpace(e.Detail)
	if detail == "" {
		return fmt.Sprintf("%v (HTTP %d)", e.kind, e.Code)
	}
	return fmt.Sprintf("%v (HTTP %d): %s", e.kind, e.Code, truncate(detail, 300))
}

func (e *statusError) Unwrap() error { return e.kind }

func classifyStatus(code int) error {
	switch {
	case code == http.StatusUnauthorized:
		return ErrAuthFailed
	case code == http.StatusForbidden:
		return ErrPermissionDenied
	case code == http.StatusTooManyRequests:
		return ErrRateLimited
	case code == http.StatusNotFound:
		return ErrUnavailable
	case code >= 500:
		return ErrUnavailable
	case code >= 400:
		return ErrInvalidRequest
	default:
		return ErrUnavailable
	}
}

// StateForError maps an adapter failure onto the lifecycle state it belongs in.
func StateForError(err error, previous State) State {
	switch {
	case err == nil:
		return previous
	case errors.Is(err, ErrAuthFailed):
		return StateAuthFailed
	case errors.Is(err, ErrPermissionDenied):
		return StatePermissionDenied
	case errors.Is(err, ErrUnsupported):
		return StateUnsupported
	case errors.Is(err, ErrRateLimited):
		if previous == StateConnected || previous == StateVerified || previous == StateDegraded {
			return StateDegraded
		}
		return StateUnavailable
	case errors.Is(err, ErrInvalidRequest):
		// A rejected request says nothing about the connection itself.
		return previous
	default:
		return StateUnavailable
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func defaultClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
			TLSHandshakeTimeout:   8 * time.Second,
			ResponseHeaderTimeout: 20 * time.Second,
			MaxIdleConns:          32,
		},
	}
}

type wire struct {
	client *http.Client
}

func (w wire) httpClient() *http.Client {
	if w.client != nil {
		return w.client
	}
	return defaultClient()
}

// doJSON performs one request, classifies failures, and optionally decodes the
// body. Returning the raw body lets adapters inspect provider-specific errors.
func (w wire) doJSON(ctx context.Context, method, rawURL string, headers map[string]string, body any) (*http.Response, []byte, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: encode request: %v", ErrInvalidRequest, err)
		}
		reader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: build request: %v", ErrInvalidRequest, err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := w.httpClient().Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, nil, fmt.Errorf("%w: %v", ErrCanceled, err)
		}
		return nil, nil, fmt.Errorf("%w: %v", ErrUnavailable, scrubURL(err.Error()))
	}
	defer resp.Body.Close()

	data, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if readErr != nil {
		return resp, nil, fmt.Errorf("%w: read response: %v", ErrUnavailable, readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp, data, &statusError{Code: resp.StatusCode, Detail: string(data), kind: classifyStatus(resp.StatusCode)}
	}
	return resp, data, nil
}

// doJSONDecode is doJSON plus strict decoding into out.
func (w wire) doJSONDecode(ctx context.Context, method, rawURL string, headers map[string]string, body, out any) ([]byte, error) {
	_, data, err := w.doJSON(ctx, method, rawURL, headers, body)
	if err != nil {
		return data, err
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return data, fmt.Errorf("%w: malformed JSON from endpoint: %v", ErrUnavailable, err)
		}
	}
	return data, nil
}

// scrubURL hides query-string values, which some providers use for keys.
func scrubURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if u.RawQuery != "" {
		u.RawQuery = "«redacted-query»"
	}
	return u.String()
}

func joinURL(base, path string) string {
	return strings.TrimRight(base, "/") + path
}

// authHeaders builds the per-provider auth header and records the secret for
// redaction by the caller.
func bearer(token string) map[string]string {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	return map[string]string{"Authorization": "Bearer " + strings.TrimSpace(token)}
}

func (c *Credential) value(key string) string {
	if c == nil {
		return ""
	}
	return strings.TrimSpace(c.Values[key])
}

// apiKeyOrToken prefers an explicit token, then a delegated access token, then
// an API key.
func (c *Credential) apiKeyOrToken() string {
	if v := c.value(FieldToken); v != "" {
		return v
	}
	if v := c.value(FieldAccessToken); v != "" {
		return v
	}
	return c.value(FieldAPIKey)
}

// customHeaders applies a user-declared header, used by gateways that expect
// something other than Authorization.
func (c *Credential) customHeaders() map[string]string {
	name, value := c.value(FieldHeaderName), c.value(FieldHeaderValue)
	if name == "" || value == "" {
		return nil
	}
	return map[string]string{name: value}
}
