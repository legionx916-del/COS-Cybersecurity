package aiconnect

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// anthropicAdapter speaks the Messages API. Auth is x-api-key (not Bearer) and
// the API version is required on every call.
type anthropicAdapter struct{ wire }

const anthropicVersion = "2023-06-01"

func (a *anthropicAdapter) Protocol() string { return ProtocolAnthropic }

func (a *anthropicAdapter) headers(c *Credential) map[string]string {
	headers := map[string]string{"anthropic-version": anthropicVersion}
	for k, v := range c.customHeaders() {
		headers[k] = v
	}
	if _, ok := headers["x-api-key"]; !ok {
		if key := c.apiKeyOrToken(); key != "" {
			headers["x-api-key"] = key
		}
	}
	return headers
}

func (a *anthropicAdapter) Prepare(_ context.Context, p *Profile, c *Credential) (*Credential, error) {
	if err := requireAuth(p, c); err != nil {
		return nil, err
	}
	return c.Clone(), nil
}

func (a *anthropicAdapter) Probe(ctx context.Context, p *Profile, c *Credential) (*Discovery, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_, err := a.wire.doJSONDecode(ctx, http.MethodGet, joinURL(p.Endpoint, "/v1/models"), a.headers(c), nil, &out)
	if err != nil {
		return nil, err
	}
	discovery := &Discovery{}
	for _, m := range out.Data {
		if m.ID != "" {
			discovery.Models = append(discovery.Models, m.ID)
		}
	}
	return discovery, nil
}

type anthropicRequest struct {
	Model      string             `json:"model"`
	MaxTokens  int                `json:"max_tokens"`
	System     string             `json:"system,omitempty"`
	Messages   []anthropicMessage `json:"messages"`
	Tools      []anthropicTool    `json:"tools,omitempty"`
	ToolChoice map[string]any     `json:"tool_choice,omitempty"`
	Stream     bool               `json:"stream,omitempty"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type anthropicTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"input_schema,omitempty"`
}

type anthropicBlock struct {
	Type   string                `json:"type"`
	Text   string                `json:"text,omitempty"`
	Source *anthropicImageSource `json:"source,omitempty"`
}

type anthropicImageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type anthropicResponse struct {
	Model   string `json:"model"`
	Content []struct {
		Type  string         `json:"type"`
		Text  string         `json:"text"`
		ID    string         `json:"id"`
		Name  string         `json:"name"`
		Input map[string]any `json:"input"`
	} `json:"content"`
	Usage struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

func (a *anthropicAdapter) buildRequest(p *Profile, req Request, stream bool) (*anthropicRequest, error) {
	model, err := pickModel(p, req)
	if err != nil {
		return nil, err
	}
	if rf := req.ResponseFormat; rf != nil && strings.ToLower(strings.TrimSpace(firstNonEmpty(rf.Type, "text"))) != "text" {
		// The Messages API has no JSON mode; pretending the output is schema-
		// constrained would be a false capability report.
		return nil, fmt.Errorf("%w: Anthropic Messages has no native structured-output mode", ErrUnsupported)
	}

	content := any(req.Prompt)
	if len(req.Images) > 0 {
		blocks := []anthropicBlock{{Type: "text", Text: req.Prompt}}
		for _, image := range req.Images {
			source := &anthropicImageSource{}
			switch {
			case image.Data != "":
				source.Type = "base64"
				source.MediaType = firstNonEmpty(image.MediaType, "image/png")
				source.Data = image.Data
			case image.URL != "":
				source.Type = "url"
				source.URL = image.URL
			default:
				return nil, fmt.Errorf("%w: each image needs a url or base64 data", ErrInvalidRequest)
			}
			blocks = append(blocks, anthropicBlock{Type: "image", Source: source})
		}
		content = blocks
	}

	request := &anthropicRequest{
		Model:     model,
		MaxTokens: maxTokens(req, 512),
		System:    req.System,
		Messages:  []anthropicMessage{{Role: "user", Content: content}},
		Stream:    stream,
	}
	for _, tool := range req.Tools {
		request.Tools = append(request.Tools, anthropicTool{Name: tool.Name, Description: tool.Description, InputSchema: tool.Schema})
	}
	switch strings.TrimSpace(req.ToolChoice) {
	case "required", "any":
		request.ToolChoice = map[string]any{"type": "any"}
	case "none":
		request.ToolChoice = map[string]any{"type": "none"}
	}
	return request, nil
}

func (a *anthropicAdapter) Execute(ctx context.Context, p *Profile, c *Credential, req Request) (*Response, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	body, err := a.buildRequest(p, req, false)
	if err != nil {
		return nil, err
	}
	var out anthropicResponse
	_, err = a.wire.doJSONDecode(ctx, http.MethodPost, joinURL(p.Endpoint, "/v1/messages"), a.headers(c), body, &out)
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	response := &Response{
		Model: firstNonEmpty(out.Model, body.Model),
		Usage: Usage{PromptTokens: out.Usage.InputTokens, CompletionTokens: out.Usage.OutputTokens},
	}
	for _, block := range out.Content {
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "tool_use":
			response.ToolCalls = append(response.ToolCalls, ToolCall{ID: block.ID, Name: block.Name, Arguments: block.Input})
		}
	}
	response.Text = text.String()
	return response, nil
}

func (a *anthropicAdapter) Stream(ctx context.Context, p *Profile, c *Credential, req Request, emit func(Delta) error) error {
	if err := requireEndpoint(p); err != nil {
		return err
	}
	body, err := a.buildRequest(p, req, true)
	if err != nil {
		return err
	}
	resp, err := openStream(ctx, a.httpClient(), http.MethodPost, joinURL(p.Endpoint, "/v1/messages"), a.headers(c), body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return readSSE(resp.Body, func(payload []byte) error {
		var event struct {
			Type  string `json:"type"`
			Delta struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"delta"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(payload, &event); err != nil {
			return nil
		}
		if event.Type == "error" && event.Error != nil {
			return fmt.Errorf("%w: %s", ErrUnavailable, event.Error.Message)
		}
		if event.Type == "content_block_delta" && event.Delta.Text != "" {
			return emit(Delta{Text: event.Delta.Text})
		}
		return nil
	})
}

func (a *anthropicAdapter) Verify(ctx context.Context, p *Profile, c *Credential) (*Verification, error) {
	ver := &Verification{At: nowUTC(), Tested: []string{"generate"}}
	model, err := pickModel(p, Request{})
	if err != nil {
		return nil, err
	}
	start := nowUTC()
	resp, err := a.Execute(ctx, p, c, Request{Prompt: "Reply with the single word: ready", MaxTokens: 16, Model: model})
	if err != nil {
		return nil, err
	}
	ver.LatencyMS = nowUTC().Sub(start).Milliseconds()
	ver.Model = resp.Model
	ver.Sample = truncate(strings.TrimSpace(resp.Text), 120)
	if ver.Sample == "" {
		ver.Failed = append(ver.Failed, "generate")
	}
	if p.Capabilities.Streaming {
		chunks := 0
		streamStart := nowUTC()
		err := a.Stream(ctx, p, c, Request{Prompt: "Reply with: ok", MaxTokens: 8, Model: model}, func(Delta) error {
			chunks++
			return nil
		})
		if err != nil || chunks == 0 {
			ver.Failed = append(ver.Failed, "streaming")
			p.Capabilities.Streaming = false
		} else {
			ver.StreamingOK = true
			ver.Tested = append(ver.Tested, "streaming")
			ver.LatencyMS += nowUTC().Sub(streamStart).Milliseconds()
		}
	}
	return ver, nil
}
