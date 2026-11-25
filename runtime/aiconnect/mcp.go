package aiconnect

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
)

// mcpAdapter speaks MCP over HTTP JSON-RPC (the streamable-HTTP transport).
// stdio-transport servers are declared unsupported: this process never spawns
// arbitrary local executables to reach an AI.
type mcpAdapter struct {
	wire

	mu       sync.Mutex
	sessions map[string]string
	counter  atomic.Int64
}

// ToolResult is the outcome of an MCP tools/call.
type ToolResult struct {
	Text    string          `json:"text"`
	IsError bool            `json:"is_error"`
	Raw     json.RawMessage `json:"raw,omitempty"`
}

// ToolCaller is implemented by connection types that expose tools but not text
// generation, such as MCP servers.
type ToolCaller interface {
	CallTool(ctx context.Context, p *Profile, c *Credential, name string, args map[string]any) (*ToolResult, error)
}

func (a *mcpAdapter) Protocol() string { return ProtocolMCP }

func (a *mcpAdapter) setSession(id, session string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sessions == nil {
		a.sessions = map[string]string{}
	}
	a.sessions[id] = session
}

func (a *mcpAdapter) session(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sessions[id]
}

func (a *mcpAdapter) headers(c *Credential, id string) map[string]string {
	headers := map[string]string{"Accept": "application/json, text/event-stream"}
	for k, v := range c.customHeaders() {
		headers[k] = v
	}
	if _, ok := headers["Authorization"]; !ok {
		for k, v := range bearer(c.apiKeyOrToken()) {
			headers[k] = v
		}
	}
	if session := a.session(id); session != "" {
		headers["Mcp-Session-Id"] = session
	}
	return headers
}

func (a *mcpAdapter) Prepare(_ context.Context, p *Profile, c *Credential) (*Credential, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	return c.Clone(), nil
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (a *mcpAdapter) rpc(ctx context.Context, p *Profile, c *Credential, method string, params any) (json.RawMessage, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      a.counter.Add(1),
		"method":  method,
	}
	if params != nil {
		payload["params"] = params
	}

	resp, data, err := a.wire.doJSON(ctx, http.MethodPost, p.Endpoint, a.headers(c, p.ID), payload)
	if err != nil {
		return nil, err
	}
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		a.setSession(p.ID, sid)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil // accepted notification
	}

	envelopeBytes := data
	if bytes.Contains(data, []byte("data:")) {
		var captured []byte
		_ = readSSE(bytes.NewReader(data), func(payload []byte) error {
			if captured == nil {
				captured = append([]byte(nil), payload...)
			}
			return nil
		})
		if captured != nil {
			envelopeBytes = captured
		}
	}

	var env rpcEnvelope
	if err := json.Unmarshal(envelopeBytes, &env); err != nil {
		return nil, fmt.Errorf("%w: MCP endpoint returned a non-JSON-RPC body: %s", ErrUnavailable, truncate(string(data), 200))
	}
	if env.Error != nil {
		if env.Error.Code == -32601 {
			return nil, fmt.Errorf("%w: %s", ErrUnsupported, env.Error.Message)
		}
		return nil, fmt.Errorf("%w: MCP error %d: %s", ErrUnavailable, env.Error.Code, env.Error.Message)
	}
	return env.Result, nil
}

func (a *mcpAdapter) initialize(ctx context.Context, p *Profile, c *Credential) (map[string]any, error) {
	result, err := a.rpc(ctx, p, c, "initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "isi-universal-connect", "version": "1.0.0"},
	})
	if err != nil {
		return nil, err
	}
	var info map[string]any
	_ = json.Unmarshal(result, &info)

	// notifications/initialized has no response; a server that rejects it is
	// still usable, so the failure is not fatal.
	_, _ = a.rpc(ctx, p, c, "notifications/initialized", nil)
	return info, nil
}

func (a *mcpAdapter) listTools(ctx context.Context, p *Profile, c *Credential) ([]string, error) {
	result, err := a.rpc(ctx, p, c, "tools/list", nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, nil
	}
	names := make([]string, 0, len(out.Tools))
	for _, tool := range out.Tools {
		if tool.Name != "" {
			names = append(names, tool.Name)
		}
	}
	return names, nil
}

func (a *mcpAdapter) Probe(ctx context.Context, p *Profile, c *Credential) (*Discovery, error) {
	info, err := a.initialize(ctx, p, c)
	if err != nil {
		return nil, err
	}
	tools, toolsErr := a.listTools(ctx, p, c)
	if toolsErr != nil && !strings.Contains(toolsErr.Error(), "method not found") {
		return nil, toolsErr
	}
	discovery := &Discovery{Tools: tools}
	if info != nil {
		if serverName, ok := info["serverInfo"].(map[string]any); ok {
			if name, ok := serverName["name"].(string); ok && name != "" {
				p.Provider = name
			}
		}
	}
	return discovery, nil
}

func (a *mcpAdapter) Verify(ctx context.Context, p *Profile, c *Credential) (*Verification, error) {
	start := nowUTC()
	ver := &Verification{At: start}
	if _, err := a.initialize(ctx, p, c); err != nil {
		return nil, err
	}
	ver.Tested = append(ver.Tested, "initialize")
	tools, err := a.listTools(ctx, p, c)
	if err != nil {
		ver.Failed = append(ver.Failed, "tools/list")
	} else {
		ver.Tested = append(ver.Tested, "tools/list")
		ver.ToolsOK = len(tools) > 0
		p.Capabilities.ToolCalling = len(tools) > 0
	}
	ver.LatencyMS = nowUTC().Sub(start).Milliseconds()
	ver.Sample = fmt.Sprintf("%d tools exposed", len(tools))
	return ver, nil
}

func (a *mcpAdapter) Execute(context.Context, *Profile, *Credential, Request) (*Response, error) {
	return nil, fmt.Errorf("%w: MCP servers expose tools, not text generation; call a tool instead", ErrUnsupported)
}

func (a *mcpAdapter) Stream(context.Context, *Profile, *Credential, Request, func(Delta) error) error {
	return fmt.Errorf("%w: MCP has no generation stream; use tools/call", ErrUnsupported)
}

func (a *mcpAdapter) CallTool(ctx context.Context, p *Profile, c *Credential, name string, args map[string]any) (*ToolResult, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("%w: tool name is required", ErrInvalidRequest)
	}
	result, err := a.rpc(ctx, p, c, "tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return nil, err
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	_ = json.Unmarshal(result, &out)
	var text strings.Builder
	for _, part := range out.Content {
		if part.Type == "text" {
			text.WriteString(part.Text)
		}
	}
	return &ToolResult{Text: text.String(), IsError: out.IsError, Raw: result}, nil
}
