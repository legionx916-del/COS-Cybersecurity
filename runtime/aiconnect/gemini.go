package aiconnect

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// geminiAdapter speaks the Generative Language API. The key travels in the
// x-goog-api-key header rather than a query string so it never lands in a URL,
// access log or error message.
type geminiAdapter struct{ wire }

func (a *geminiAdapter) Protocol() string { return ProtocolGemini }

func (a *geminiAdapter) headers(c *Credential) map[string]string {
	headers := map[string]string{}
	for k, v := range c.customHeaders() {
		headers[k] = v
	}
	if _, ok := headers["x-goog-api-key"]; !ok {
		if key := c.apiKeyOrToken(); key != "" {
			headers["x-goog-api-key"] = key
		}
	}
	return headers
}

func (a *geminiAdapter) Prepare(_ context.Context, p *Profile, c *Credential) (*Credential, error) {
	if err := requireAuth(p, c); err != nil {
		return nil, err
	}
	return c.Clone(), nil
}

func (a *geminiAdapter) Probe(ctx context.Context, p *Profile, c *Credential) (*Discovery, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	var out struct {
		Models []struct {
			Name                       string   `json:"name"`
			InputTokenLimit            int      `json:"inputTokenLimit"`
			SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	_, err := a.wire.doJSONDecode(ctx, http.MethodGet, joinURL(p.Endpoint, "/v1beta/models"), a.headers(c), nil, &out)
	if err != nil {
		return nil, err
	}
	discovery := &Discovery{}
	contextWindow := 0
	for _, m := range out.Models {
		name := strings.TrimPrefix(m.Name, "models/")
		if name == "" {
			continue
		}
		discovery.Models = append(discovery.Models, name)
		if m.InputTokenLimit > contextWindow {
			contextWindow = m.InputTokenLimit
		}
	}
	if contextWindow > 0 {
		discovery.Capabilities = &Capabilities{ContextWindow: contextWindow}
	}
	return discovery, nil
}

type geminiRequest struct {
	Contents []struct {
		Role  string `json:"role,omitempty"`
		Parts []struct {
			Text string `json:"text"`
		} `json:"parts"`
	} `json:"contents"`
	SystemInstruction *struct {
		Parts []struct {
			Text string `json:"text"`
		} `json:"parts"`
	} `json:"systemInstruction,omitempty"`
	GenerationConfig struct {
		MaxOutputTokens int     `json:"maxOutputTokens,omitempty"`
		Temperature     float64 `json:"temperature"`
	} `json:"generationConfig"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
	} `json:"usageMetadata"`
	Error *struct {
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

func geminiPath(model, action string) string {
	return "/v1beta/models/" + url.PathEscape(model) + ":" + action
}

func (a *geminiAdapter) buildRequest(p *Profile, req Request) (*geminiRequest, string, error) {
	model, err := pickModel(p, req)
	if err != nil {
		return nil, "", err
	}
	body := &geminiRequest{}
	body.Contents = []struct {
		Role  string `json:"role,omitempty"`
		Parts []struct {
			Text string `json:"text"`
		} `json:"parts"`
	}{{Role: "user", Parts: []struct {
		Text string `json:"text"`
	}{{Text: req.Prompt}}}}
	body.GenerationConfig.MaxOutputTokens = maxTokens(req, 512)
	if strings.TrimSpace(req.System) != "" {
		body.SystemInstruction = &struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		}{Parts: []struct {
			Text string `json:"text"`
		}{{Text: req.System}}}
	}
	return body, model, nil
}

func (a *geminiAdapter) Execute(ctx context.Context, p *Profile, c *Credential, req Request) (*Response, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	body, model, err := a.buildRequest(p, req)
	if err != nil {
		return nil, err
	}
	var out geminiResponse
	_, err = a.wire.doJSONDecode(ctx, http.MethodPost, joinURL(p.Endpoint, geminiPath(model, "generateContent")), a.headers(c), body, &out)
	if err != nil {
		return nil, err
	}
	if len(out.Candidates) == 0 {
		return nil, fmt.Errorf("%w: generateContent returned no candidates", ErrUnavailable)
	}
	var text strings.Builder
	for _, part := range out.Candidates[0].Content.Parts {
		text.WriteString(part.Text)
	}
	return &Response{
		Text:  text.String(),
		Model: model,
		Usage: Usage{PromptTokens: out.UsageMetadata.PromptTokenCount, CompletionTokens: out.UsageMetadata.CandidatesTokenCount},
	}, nil
}

func (a *geminiAdapter) Stream(ctx context.Context, p *Profile, c *Credential, req Request, emit func(Delta) error) error {
	if err := requireEndpoint(p); err != nil {
		return err
	}
	body, model, err := a.buildRequest(p, req)
	if err != nil {
		return err
	}
	target := joinURL(p.Endpoint, geminiPath(model, "streamGenerateContent")) + "?alt=sse"
	resp, err := openStream(ctx, a.httpClient(), http.MethodPost, target, a.headers(c), body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return readSSE(resp.Body, func(payload []byte) error {
		var chunk geminiResponse
		if err := json.Unmarshal(payload, &chunk); err != nil {
			return nil
		}
		for _, candidate := range chunk.Candidates {
			for _, part := range candidate.Content.Parts {
				if part.Text != "" {
					if err := emit(Delta{Text: part.Text}); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

func (a *geminiAdapter) Verify(ctx context.Context, p *Profile, c *Credential) (*Verification, error) {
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
