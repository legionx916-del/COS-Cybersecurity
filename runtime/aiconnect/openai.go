package aiconnect

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// openAIAdapter speaks the OpenAI chat-completions contract, which is also the
// de-facto interface of most gateways, self-hosted runtimes and LAN deployments
// (vLLM, LM Studio, llama.cpp server, OpenRouter, LiteLLM and others).
type openAIAdapter struct{ wire }

func (a *openAIAdapter) Protocol() string { return ProtocolOpenAIChat }

func (a *openAIAdapter) Prepare(_ context.Context, p *Profile, c *Credential) (*Credential, error) {
	if err := requireAuth(p, c); err != nil {
		return nil, err
	}
	return c.Clone(), nil
}

func (a *openAIAdapter) authHeaders(c *Credential) map[string]string {
	headers := map[string]string{}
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

type openAIModels struct {
	Data []struct {
		ID      string `json:"id"`
		Context int    `json:"context_length"`
	} `json:"data"`
	Models []struct {
		Name string `json:"name"`
	} `json:"models"`
}

func (a *openAIAdapter) Probe(ctx context.Context, p *Profile, c *Credential) (*Discovery, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	var out openAIModels
	_, err := a.wire.doJSONDecode(ctx, http.MethodGet, joinURL(p.Endpoint, "/models"), a.authHeaders(c), nil, &out)
	if err != nil {
		return nil, err
	}
	discovery := &Discovery{}
	contextWindow := 0
	for _, m := range out.Data {
		if m.ID != "" {
			discovery.Models = append(discovery.Models, m.ID)
		}
		if m.Context > contextWindow {
			contextWindow = m.Context
		}
	}
	for _, m := range out.Models {
		if m.Name != "" {
			discovery.Models = append(discovery.Models, m.Name)
		}
	}
	if contextWindow > 0 {
		discovery.Capabilities = &Capabilities{ContextWindow: contextWindow}
	}
	return discovery, nil
}

type oaChatRequest struct {
	Model          string       `json:"model"`
	Messages       []oaMessage  `json:"messages"`
	MaxTokens      int          `json:"max_tokens,omitempty"`
	Temperature    float64      `json:"temperature"`
	Stream         bool         `json:"stream,omitempty"`
	Tools          []oaToolSpec `json:"tools,omitempty"`
	ToolChoice     any          `json:"tool_choice,omitempty"`
	ResponseFormat any          `json:"response_format,omitempty"`
}

type oaMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type oaImageURL struct {
	URL string `json:"url"`
}

type oaContentPart struct {
	Type     string      `json:"type"`
	Text     string      `json:"text,omitempty"`
	ImageURL *oaImageURL `json:"image_url,omitempty"`
}

type oaToolSpec struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description,omitempty"`
		Parameters  map[string]any `json:"parameters,omitempty"`
	} `json:"function"`
}

type oaChatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

func (a *openAIAdapter) buildRequest(p *Profile, req Request, stream bool) (*oaChatRequest, error) {
	model, err := pickModel(p, req)
	if err != nil {
		return nil, err
	}
	messages := make([]oaMessage, 0, 2)
	if strings.TrimSpace(req.System) != "" {
		messages = append(messages, oaMessage{Role: "system", Content: req.System})
	}
	content := any(req.Prompt)
	if len(req.Images) > 0 {
		parts := []oaContentPart{{Type: "text", Text: req.Prompt}}
		for _, image := range req.Images {
			target := image.URL
			if target == "" && image.Data != "" {
				target = "data:" + firstNonEmpty(image.MediaType, "image/png") + ";base64," + image.Data
			}
			if target == "" {
				return nil, fmt.Errorf("%w: each image needs a url or base64 data", ErrInvalidRequest)
			}
			parts = append(parts, oaContentPart{Type: "image_url", ImageURL: &oaImageURL{URL: target}})
		}
		content = parts
	}
	messages = append(messages, oaMessage{Role: "user", Content: content})

	body := &oaChatRequest{
		Model:     model,
		Messages:  messages,
		MaxTokens: maxTokens(req, 512),
		Stream:    stream,
	}
	for _, tool := range req.Tools {
		var spec oaToolSpec
		spec.Type = "function"
		spec.Function.Name = tool.Name
		spec.Function.Description = tool.Description
		spec.Function.Parameters = tool.Schema
		body.Tools = append(body.Tools, spec)
	}
	if choice := strings.TrimSpace(req.ToolChoice); choice != "" {
		body.ToolChoice = choice
	}
	if rf := req.ResponseFormat; rf != nil {
		switch strings.ToLower(strings.TrimSpace(firstNonEmpty(rf.Type, "text"))) {
		case "", "text":
		case "json_object":
			body.ResponseFormat = map[string]any{"type": "json_object"}
		case "json_schema":
			if rf.Schema == nil {
				return nil, fmt.Errorf("%w: json_schema requires a schema", ErrInvalidRequest)
			}
			body.ResponseFormat = map[string]any{
				"type": "json_schema",
				"json_schema": map[string]any{
					"name":   firstNonEmpty(rf.Name, "isi_output"),
					"schema": rf.Schema,
					"strict": rf.Strict,
				},
			}
		default:
			return nil, fmt.Errorf("%w: response format %q is not supported by the OpenAI adapter", ErrUnsupported, rf.Type)
		}
	}
	return body, nil
}

func (a *openAIAdapter) Execute(ctx context.Context, p *Profile, c *Credential, req Request) (*Response, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	body, err := a.buildRequest(p, req, false)
	if err != nil {
		return nil, err
	}
	var out oaChatResponse
	_, err = a.wire.doJSONDecode(ctx, http.MethodPost, joinURL(p.Endpoint, "/chat/completions"), a.authHeaders(c), body, &out)
	if err != nil {
		return nil, err
	}
	if len(out.Choices) == 0 {
		return nil, fmt.Errorf("%w: chat completions returned no choices", ErrUnavailable)
	}
	resp := &Response{
		Text:  out.Choices[0].Message.Content,
		Model: firstNonEmpty(out.Model, body.Model),
		Usage: Usage{PromptTokens: out.Usage.PromptTokens, CompletionTokens: out.Usage.CompletionTokens},
	}
	for _, call := range out.Choices[0].Message.ToolCalls {
		resp.ToolCalls = append(resp.ToolCalls, ToolCall{
			ID:        call.ID,
			Name:      call.Function.Name,
			Arguments: parseArguments(call.Function.Arguments),
		})
	}
	return resp, nil
}

func (a *openAIAdapter) Stream(ctx context.Context, p *Profile, c *Credential, req Request, emit func(Delta) error) error {
	if err := requireEndpoint(p); err != nil {
		return err
	}
	body, err := a.buildRequest(p, req, true)
	if err != nil {
		return err
	}
	resp, err := openStream(ctx, a.httpClient(), http.MethodPost, joinURL(p.Endpoint, "/chat/completions"), a.authHeaders(c), body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return readSSE(resp.Body, func(payload []byte) error {
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(payload, &chunk); err != nil {
			return nil // tolerate keep-alive payloads the provider did not document
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			return fmt.Errorf("%w: %s", ErrUnavailable, chunk.Error.Message)
		}
		for _, choice := range chunk.Choices {
			if choice.Delta.Content != "" {
				if err := emit(Delta{Text: choice.Delta.Content}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (a *openAIAdapter) Verify(ctx context.Context, p *Profile, c *Credential) (*Verification, error) {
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
	if strings.TrimSpace(ver.Sample) == "" && len(resp.ToolCalls) == 0 {
		ver.Failed = append(ver.Failed, "generate")
	}

	if p.Capabilities.Streaming {
		streamStart := nowUTC()
		chunks := 0
		err := a.Stream(ctx, p, c, Request{Prompt: "Reply with: ok", MaxTokens: 8, Model: model}, func(Delta) error {
			chunks++
			return nil
		})
		if err != nil || chunks == 0 {
			ver.Failed = append(ver.Failed, "streaming")
		} else {
			ver.StreamingOK = true
			ver.Tested = append(ver.Tested, "streaming")
			ver.LatencyMS += nowUTC().Sub(streamStart).Milliseconds()
		}
	}

	if len(ver.Failed) > 0 {
		p.Capabilities.Streaming = false
	}
	return ver, nil
}

func parseArguments(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string]any{"_raw": truncate(raw, 400)}
	}
	return out
}
