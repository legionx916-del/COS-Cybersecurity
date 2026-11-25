package aiconnect

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Protocol identifiers. A profile's protocol selects the adapter that knows how
// to speak to it; unknown protocols are reported as unsupported instead of being
// approximated.
const (
	ProtocolOpenAIChat  = "openai-chat"
	ProtocolAnthropic   = "anthropic-messages"
	ProtocolGemini      = "gemini-generatecontent"
	ProtocolOllama      = "ollama-chat"
	ProtocolMCP         = "mcp-jsonrpc"
	ProtocolA2A         = "a2a-jsonrpc"
	ProtocolOAuthOpenAI = "openai-chat+oauth2"
	ProtocolUnsupported = "unsupported"
)

// Adapter is one connection method. Prepare is called while authenticating and
// may return a derived credential (for example an OAuth access token); the
// derived value stays in memory only.
type Adapter interface {
	Protocol() string
	Prepare(ctx context.Context, p *Profile, c *Credential) (*Credential, error)
	Probe(ctx context.Context, p *Profile, c *Credential) (*Discovery, error)
	Verify(ctx context.Context, p *Profile, c *Credential) (*Verification, error)
	Execute(ctx context.Context, p *Profile, c *Credential, req Request) (*Response, error)
	Stream(ctx context.Context, p *Profile, c *Credential, req Request, emit func(Delta) error) error
}

// AdapterFor returns the adapter for a profile's protocol using default
// transport settings.
func AdapterFor(p Profile) Adapter {
	return adapterFor(p, nil)
}

func adapterFor(p Profile, client *http.Client) Adapter {
	w := wire{client: client}
	switch p.Protocol {
	case ProtocolOpenAIChat:
		return &openAIAdapter{wire: w}
	case ProtocolAnthropic:
		return &anthropicAdapter{wire: w}
	case ProtocolGemini:
		return &geminiAdapter{wire: w}
	case ProtocolOllama:
		return &ollamaAdapter{wire: w}
	case ProtocolMCP:
		return &mcpAdapter{wire: w}
	case ProtocolA2A:
		return &a2aAdapter{wire: w}
	case ProtocolOAuthOpenAI:
		return &oauthOpenAIAdapter{wire: w, resource: &openAIAdapter{wire: w}}
	default:
		return &unsupportedAdapter{reason: p.failureReason()}
	}
}

func (p Profile) failureReason() string {
	if p.StateReason != "" {
		return p.StateReason
	}
	if p.Protocol == ProtocolUnsupported || p.Protocol == "" {
		return "no documented programmatic inference interface is configured for this connection type"
	}
	return "protocol " + p.Protocol + " is not implemented"
}

// unsupportedAdapter refuses every operation with a reason. It is the honest
// answer for native apps, browser sessions and outbound-only integrations: ISI
// never infers permission to use private inference from local presence.
type unsupportedAdapter struct {
	reason string
}

func (a *unsupportedAdapter) Protocol() string { return ProtocolUnsupported }

func (a *unsupportedAdapter) fail() error {
	return fmt.Errorf("%w: %s", ErrUnsupported, a.reason)
}

func (a *unsupportedAdapter) Prepare(context.Context, *Profile, *Credential) (*Credential, error) {
	return nil, a.fail()
}

func (a *unsupportedAdapter) Probe(context.Context, *Profile, *Credential) (*Discovery, error) {
	return nil, a.fail()
}

func (a *unsupportedAdapter) Verify(context.Context, *Profile, *Credential) (*Verification, error) {
	return nil, a.fail()
}

func (a *unsupportedAdapter) Execute(context.Context, *Profile, *Credential, Request) (*Response, error) {
	return nil, a.fail()
}

func (a *unsupportedAdapter) Stream(context.Context, *Profile, *Credential, Request, func(Delta) error) error {
	return a.fail()
}

// requireEndpoint rejects calls before any network activity happens.
func requireEndpoint(p *Profile) error {
	if strings.TrimSpace(p.Endpoint) == "" {
		return fmt.Errorf("%w: set an endpoint for profile %q first", ErrEndpointMissing, p.ID)
	}
	return nil
}

// requireAuth verifies the credential material matches the profile's declared
// auth methods. It never performs network I/O.
func requireAuth(p *Profile, c *Credential) error {
	if c == nil || len(c.Values) == 0 {
		if p.RequiresCredentials {
			return fmt.Errorf("%w: profile %q needs credentials (%s)",
				ErrAuthFailed, p.ID, joinAuth(p.AuthMethods))
		}
		return nil
	}
	if c.customHeaders() != nil {
		return nil
	}
	if !p.RequiresCredentials {
		return nil
	}
	if c.apiKeyOrToken() != "" || c.value(FieldRefreshToken) != "" || c.value(FieldAccessToken) != "" {
		return nil
	}
	return fmt.Errorf("%w: credential for %q has no api_key, token or refresh_token field", ErrAuthFailed, p.ID)
}

func joinAuth(methods []AuthMethod) string {
	if len(methods) == 0 {
		return "none declared"
	}
	parts := make([]string, len(methods))
	for i, m := range methods {
		parts[i] = string(m)
	}
	return strings.Join(parts, "|")
}

func pickModel(p *Profile, req Request) (string, error) {
	for _, candidate := range []string{req.Model, p.Model} {
		if strings.TrimSpace(candidate) != "" {
			return strings.TrimSpace(candidate), nil
		}
	}
	if len(p.Models) > 0 {
		return p.Models[0], nil
	}
	return "", fmt.Errorf("%w: profile %q has no model selected and the endpoint advertised none", ErrInvalidRequest, p.ID)
}

func maxTokens(req Request, fallback int) int {
	if req.MaxTokens > 0 {
		return req.MaxTokens
	}
	return fallback
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// openStream issues a request whose body is consumed incrementally.
func openStream(ctx context.Context, client *http.Client, method, rawURL string, headers map[string]string, body any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("%w: encode request: %v", ErrInvalidRequest, err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrInvalidRequest, err)
	}
	req.Header.Set("Accept", "text/event-stream, application/x-ndjson, application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	if client == nil {
		client = defaultClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%w: %v", ErrCanceled, err)
		}
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, scrubURL(err.Error()))
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		return nil, &statusError{Code: resp.StatusCode, Detail: string(data), kind: classifyStatus(resp.StatusCode)}
	}
	return resp, nil
}

// readSSE walks a "data: {...}" event stream and hands each payload to fn.
// Comment lines and the OpenAI "[DONE]" sentinel terminate or are skipped.
func readSSE(body io.Reader, fn func(payload []byte) error) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		if err := fn([]byte(payload)); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// readNDJSON walks newline-delimited JSON (used by Ollama).
func readNDJSON(body io.Reader, fn func(payload []byte) error) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		if err := fn(append([]byte(nil), line...)); err != nil {
			return err
		}
	}
	return scanner.Err()
}
