package aiconnect

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// ollamaAdapter talks to a local Ollama runtime. It needs no cloud credential;
// an optional bearer token is forwarded for reverse-proxied deployments.
type ollamaAdapter struct{ wire }

func (a *ollamaAdapter) Protocol() string { return ProtocolOllama }

func (a *ollamaAdapter) headers(c *Credential) map[string]string {
	headers := map[string]string{}
	for k, v := range c.customHeaders() {
		headers[k] = v
	}
	if token := c.apiKeyOrToken(); token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	return headers
}

func (a *ollamaAdapter) Prepare(_ context.Context, p *Profile, c *Credential) (*Credential, error) {
	// Ollama is unauthenticated by default, so a missing credential is fine.
	return c.Clone(), nil
}

func (a *ollamaAdapter) Probe(ctx context.Context, p *Profile, c *Credential) (*Discovery, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	var out struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	_, err := a.wire.doJSONDecode(ctx, http.MethodGet, joinURL(p.Endpoint, "/api/tags"), a.headers(c), nil, &out)
	if err != nil {
		return nil, err
	}
	discovery := &Discovery{}
	for _, m := range out.Models {
		name := firstNonEmpty(m.Name, m.Model)
		if name != "" {
			discovery.Models = append(discovery.Models, name)
		}
	}
	return discovery, nil
}

type ollamaRequest struct {
	Model    string          `json:"model"`
	Messages []ollamaMessage `json:"messages"`
	Stream   bool            `json:"stream"`
	Format   any             `json:"format,omitempty"`
	Options  *ollamaOptions  `json:"options,omitempty"`
}

type ollamaMessage struct {
	Role    string   `json:"role"`
	Content string   `json:"content"`
	Images  []string `json:"images,omitempty"`
}

type ollamaOptions struct {
	NumPredict int `json:"num_predict,omitempty"`
}

type ollamaResponse struct {
	Model   string `json:"model"`
	Message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"message"`
	Done            bool   `json:"done"`
	PromptEvalCount int    `json:"prompt_eval_count"`
	EvalCount       int    `json:"eval_count"`
	Error           string `json:"error"`
}

func (a *ollamaAdapter) buildRequest(p *Profile, req Request, stream bool) (*ollamaRequest, error) {
	model, err := pickModel(p, req)
	if err != nil {
		return nil, err
	}
	messages := make([]ollamaMessage, 0, 2)
	if strings.TrimSpace(req.System) != "" {
		messages = append(messages, ollamaMessage{Role: "system", Content: req.System})
	}
	user := ollamaMessage{Role: "user", Content: req.Prompt}
	for _, image := range req.Images {
		if image.Data == "" {
			return nil, fmt.Errorf("%w: Ollama accepts base64 image data, not remote URLs", ErrUnsupported)
		}
		user.Images = append(user.Images, image.Data)
	}
	messages = append(messages, user)

	request := &ollamaRequest{
		Model:    model,
		Messages: messages,
		Stream:   stream,
		Options:  &ollamaOptions{NumPredict: maxTokens(req, 512)},
	}
	if rf := req.ResponseFormat; rf != nil {
		switch strings.ToLower(strings.TrimSpace(firstNonEmpty(rf.Type, "text"))) {
		case "", "text":
		case "json_object":
			request.Format = "json"
		case "json_schema":
			if rf.Schema == nil {
				return nil, fmt.Errorf("%w: json_schema requires a schema", ErrInvalidRequest)
			}
			request.Format = rf.Schema
		default:
			return nil, fmt.Errorf("%w: response format %q is not supported by the Ollama adapter", ErrUnsupported, rf.Type)
		}
	}
	return request, nil
}

func (a *ollamaAdapter) Execute(ctx context.Context, p *Profile, c *Credential, req Request) (*Response, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	body, err := a.buildRequest(p, req, false)
	if err != nil {
		return nil, err
	}
	var out ollamaResponse
	_, err = a.wire.doJSONDecode(ctx, http.MethodPost, joinURL(p.Endpoint, "/api/chat"), a.headers(c), body, &out)
	if err != nil {
		return nil, err
	}
	if out.Error != "" {
		return nil, fmt.Errorf("%w: %s", ErrUnavailable, out.Error)
	}
	return &Response{
		Text:  out.Message.Content,
		Model: firstNonEmpty(out.Model, body.Model),
		Usage: Usage{PromptTokens: out.PromptEvalCount, CompletionTokens: out.EvalCount},
	}, nil
}

func (a *ollamaAdapter) Stream(ctx context.Context, p *Profile, c *Credential, req Request, emit func(Delta) error) error {
	if err := requireEndpoint(p); err != nil {
		return err
	}
	body, err := a.buildRequest(p, req, true)
	if err != nil {
		return err
	}
	resp, err := openStream(ctx, a.httpClient(), http.MethodPost, joinURL(p.Endpoint, "/api/chat"), a.headers(c), body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return readNDJSON(resp.Body, func(payload []byte) error {
		var chunk ollamaResponse
		if err := json.Unmarshal(payload, &chunk); err != nil {
			return nil
		}
		if chunk.Error != "" {
			return fmt.Errorf("%w: %s", ErrUnavailable, chunk.Error)
		}
		if chunk.Message.Content != "" {
			return emit(Delta{Text: chunk.Message.Content})
		}
		return nil
	})
}

func (a *ollamaAdapter) Verify(ctx context.Context, p *Profile, c *Credential) (*Verification, error) {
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
			ver.LatencyMS += nowUTC().Sub(start).Milliseconds()
		}
	}
	return ver, nil
}
