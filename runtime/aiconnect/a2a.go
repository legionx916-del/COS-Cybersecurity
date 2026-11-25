package aiconnect

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// a2aAdapter speaks A2A: an agent card for discovery, then JSON-RPC
// message/send for work. Streaming (message/stream) is declared as a documented
// limitation rather than pretended.
type a2aAdapter struct {
	wire
	counter int
}

func (a *a2aAdapter) Protocol() string { return ProtocolA2A }

func (a *a2aAdapter) headers(c *Credential) map[string]string {
	headers := map[string]string{"Accept": "application/json"}
	for k, v := range c.customHeaders() {
		headers[k] = v
	}
	if _, ok := headers["Authorization"]; !ok {
		for k, v := range bearer(c.apiKeyOrToken()) {
			headers[k] = v
		}
	}
	return headers
}

func (a *a2aAdapter) Prepare(_ context.Context, p *Profile, c *Credential) (*Credential, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	return c.Clone(), nil
}

type a2aCardWire struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	URL         string `json:"url"`
	Version     string `json:"version"`
	Skills      []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"skills"`
	Capabilities struct {
		Streaming bool `json:"streaming"`
	} `json:"capabilities"`
	DefaultInputModes  []string `json:"defaultInputModes"`
	DefaultOutputModes []string `json:"defaultOutputModes"`
}

func (a *a2aAdapter) fetchCard(ctx context.Context, p *Profile, c *Credential) (*AgentCard, error) {
	paths := []string{"/.well-known/agent.json", "/.well-known/agent-card.json"}
	var lastErr error
	for _, path := range paths {
		var card a2aCardWire
		_, err := a.wire.doJSONDecode(ctx, http.MethodGet, joinURL(p.Endpoint, path), a.headers(c), nil, &card)
		if err != nil {
			lastErr = err
			continue
		}
		out := &AgentCard{
			Name:        card.Name,
			Description: card.Description,
			URL:         card.URL,
			Version:     card.Version,
			Streaming:   card.Capabilities.Streaming,
		}
		for _, skill := range card.Skills {
			name := firstNonEmpty(skill.Name, skill.ID)
			if name != "" {
				out.Skills = append(out.Skills, name)
			}
		}
		return out, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%w: no A2A agent card found", ErrUnavailable)
	}
	return nil, lastErr
}

func (a *a2aAdapter) Probe(ctx context.Context, p *Profile, c *Credential) (*Discovery, error) {
	card, err := a.fetchCard(ctx, p, c)
	if err != nil {
		return nil, err
	}
	return &Discovery{
		AgentCard:    card,
		Capabilities: &Capabilities{TextGeneration: true, Streaming: card.Streaming},
	}, nil
}

func a2aMessageID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "isi-message"
	}
	return "isi-" + hex.EncodeToString(buf)
}

func (a *a2aAdapter) send(ctx context.Context, p *Profile, c *Credential, prompt string) (string, json.RawMessage, error) {
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      fmt.Sprintf("isi-%d", a.counter+1),
		"method":  "message/send",
		"params": map[string]any{
			"message": map[string]any{
				"role":      "user",
				"parts":     []any{map[string]any{"kind": "text", "text": prompt}},
				"messageId": a2aMessageID(),
			},
		},
	}
	a.counter++

	resp, data, err := a.wire.doJSON(ctx, http.MethodPost, p.Endpoint, a.headers(c), payload)
	if err != nil {
		return "", nil, err
	}
	if resp.StatusCode == http.StatusNoContent || len(data) == 0 {
		return "", nil, fmt.Errorf("%w: A2A endpoint accepted the message but returned no result", ErrUnavailable)
	}

	var env struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return "", nil, fmt.Errorf("%w: A2A endpoint returned a non-JSON-RPC body", ErrUnavailable)
	}
	if env.Error != nil {
		if env.Error.Code == -32601 {
			return "", nil, fmt.Errorf("%w: %s", ErrUnsupported, env.Error.Message)
		}
		return "", nil, fmt.Errorf("%w: A2A error %d: %s", ErrUnavailable, env.Error.Code, env.Error.Message)
	}
	return extractTextParts(env.Result), env.Result, nil
}

// extractTextParts collects every {"kind":"text","text":...} part in an A2A
// result, whether it arrived as a Message, a Task artifact or a status update.
func extractTextParts(raw json.RawMessage) string {
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return ""
	}
	var parts []string
	var walk func(node any)
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			if kind, _ := value["kind"].(string); kind == "text" {
				if text, ok := value["text"].(string); ok && text != "" {
					parts = append(parts, text)
					return
				}
			}
			for _, child := range value {
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(decoded)
	return strings.Join(parts, "\n")
}

func (a *a2aAdapter) Execute(ctx context.Context, p *Profile, c *Credential, req Request) (*Response, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	text, _, err := a.send(ctx, p, c, req.Prompt)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("%w: A2A agent returned a result without text parts", ErrUnavailable)
	}
	return &Response{Text: text, Model: firstNonEmpty(p.Provider, p.ID, "a2a")}, nil
}

func (a *a2aAdapter) Stream(context.Context, *Profile, *Credential, Request, func(Delta) error) error {
	return fmt.Errorf("%w: A2A streaming (message/stream) is not implemented; use message/send", ErrUnsupported)
}

func (a *a2aAdapter) Verify(ctx context.Context, p *Profile, c *Credential) (*Verification, error) {
	start := nowUTC()
	ver := &Verification{At: start}
	card, err := a.fetchCard(ctx, p, c)
	if err != nil {
		return nil, err
	}
	ver.Tested = append(ver.Tested, "agent-card")
	ver.Model = card.Name

	text, _, err := a.send(ctx, p, c, "Reply with the single word: ready")
	if err != nil {
		return nil, err
	}
	ver.Tested = append(ver.Tested, "message/send")
	ver.Sample = truncate(strings.TrimSpace(text), 120)
	if ver.Sample == "" {
		ver.Failed = append(ver.Failed, "message/send")
	}
	ver.LatencyMS = nowUTC().Sub(start).Milliseconds()
	return ver, nil
}
