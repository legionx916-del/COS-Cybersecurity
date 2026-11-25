package aiconnect

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// azureAdapter talks to an Azure OpenAI deployment. It is deliberately separate
// from the OpenAI adapter: Azure authenticates with `api-key` (or an Entra ID
// bearer token), addresses a deployment rather than a model, and requires an
// api-version query parameter.
type azureAdapter struct{ wire }

const defaultAzureAPIVersion = "2024-10-21"

func (a *azureAdapter) Protocol() string { return ProtocolAzureOpenAI }

func (a *azureAdapter) deployment(p *Profile, req Request) (string, error) {
	name := strings.TrimSpace(firstNonEmpty(req.Model, p.Model))
	if name == "" {
		return "", fmt.Errorf("%w: Azure OpenAI needs a deployment name in the model field", ErrInvalidRequest)
	}
	return name, nil
}

func (a *azureAdapter) chatURL(p *Profile, deployment string) string {
	version := firstNonEmpty(p.APIVersion, defaultAzureAPIVersion)
	return joinURL(p.Endpoint, "/openai/deployments/"+url.PathEscape(deployment)+"/chat/completions?api-version="+url.QueryEscape(version))
}

func (a *azureAdapter) headers(c *Credential) map[string]string {
	headers := map[string]string{}
	for k, v := range c.customHeaders() {
		headers[k] = v
	}
	switch {
	case c.value(FieldToken) != "":
		headers["Authorization"] = "Bearer " + c.value(FieldToken)
	case c.value(FieldAccessToken) != "":
		headers["Authorization"] = "Bearer " + c.value(FieldAccessToken)
	case c.value(FieldAPIKey) != "":
		headers["api-key"] = c.value(FieldAPIKey)
	}
	return headers
}

func (a *azureAdapter) Prepare(_ context.Context, p *Profile, c *Credential) (*Credential, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	if c == nil || (c.value(FieldAPIKey) == "" && c.value(FieldToken) == "" && c.value(FieldAccessToken) == "" && c.customHeaders() == nil) {
		return nil, fmt.Errorf("%w: Azure OpenAI needs an api-key or a delegated bearer token", ErrAuthFailed)
	}
	if _, err := a.deployment(p, Request{}); err != nil {
		return nil, err
	}
	return c.Clone(), nil
}

func (a *azureAdapter) Probe(ctx context.Context, p *Profile, c *Credential) (*Discovery, error) {
	if err := requireEndpoint(p); err != nil {
		return nil, err
	}
	// The data plane has no model-listing endpoint, so connection proof is a
	// real (one-token) completion against the deployment.
	if _, err := a.complete(ctx, p, c, "ping", 1); err != nil {
		return nil, err
	}
	deployment, err := a.deployment(p, Request{})
	if err != nil {
		return nil, err
	}
	return &Discovery{Models: []string{deployment}}, nil
}

func (a *azureAdapter) complete(ctx context.Context, p *Profile, c *Credential, prompt string, maxTokens int) (string, error) {
	deployment, err := a.deployment(p, Request{Model: p.Model})
	if err != nil {
		return "", err
	}
	body, err := (&openAIAdapter{wire: a.wire}).buildRequest(p, Request{Prompt: prompt, MaxTokens: maxTokens, Model: deployment}, false)
	if err != nil {
		return "", err
	}
	var out oaChatResponse
	_, err = a.wire.doJSONDecode(ctx, http.MethodPost, a.chatURL(p, deployment), a.headers(c), body, &out)
	if err != nil {
		return "", err
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("%w: Azure OpenAI returned no choices (check the deployment name)", ErrUnavailable)
	}
	return out.Choices[0].Message.Content, nil
}

func (a *azureAdapter) Verify(ctx context.Context, p *Profile, c *Credential) (*Verification, error) {
	ver := &Verification{At: nowUTC(), Tested: []string{"generate"}}
	start := nowUTC()
	text, err := a.complete(ctx, p, c, "Reply with the single word: ready", 16)
	if err != nil {
		return nil, err
	}
	ver.LatencyMS = nowUTC().Sub(start).Milliseconds()
	ver.Model = p.Model
	ver.Sample = truncate(strings.TrimSpace(text), 120)
	if ver.Sample == "" {
		ver.Failed = append(ver.Failed, "generate")
	}

	if p.Capabilities.Streaming {
		chunks := 0
		err := a.Stream(ctx, p, c, Request{Prompt: "Reply with: ok", MaxTokens: 8}, func(Delta) error {
			chunks++
			return nil
		})
		if err != nil || chunks == 0 {
			ver.Failed = append(ver.Failed, "streaming")
			p.Capabilities.Streaming = false
		} else {
			ver.StreamingOK = true
			ver.Tested = append(ver.Tested, "streaming")
		}
	}
	return ver, nil
}

func (a *azureAdapter) Execute(ctx context.Context, p *Profile, c *Credential, req Request) (*Response, error) {
	deployment, err := a.deployment(p, req)
	if err != nil {
		return nil, err
	}
	body, err := (&openAIAdapter{wire: a.wire}).buildRequest(p, req, false)
	if err != nil {
		return nil, err
	}
	var out oaChatResponse
	_, err = a.wire.doJSONDecode(ctx, http.MethodPost, a.chatURL(p, deployment), a.headers(c), body, &out)
	if err != nil {
		return nil, err
	}
	if len(out.Choices) == 0 {
		return nil, fmt.Errorf("%w: Azure OpenAI returned no choices", ErrUnavailable)
	}
	resp := &Response{
		Text:  out.Choices[0].Message.Content,
		Model: firstNonEmpty(out.Model, deployment),
		Usage: Usage{PromptTokens: out.Usage.PromptTokens, CompletionTokens: out.Usage.CompletionTokens},
	}
	for _, call := range out.Choices[0].Message.ToolCalls {
		resp.ToolCalls = append(resp.ToolCalls, ToolCall{ID: call.ID, Name: call.Function.Name, Arguments: parseArguments(call.Function.Arguments)})
	}
	return resp, nil
}

func (a *azureAdapter) Stream(ctx context.Context, p *Profile, c *Credential, req Request, emit func(Delta) error) error {
	deployment, err := a.deployment(p, req)
	if err != nil {
		return err
	}
	body, err := (&openAIAdapter{wire: a.wire}).buildRequest(p, req, true)
	if err != nil {
		return err
	}
	resp, err := openStream(ctx, a.httpClient(), http.MethodPost, a.chatURL(p, deployment), a.headers(c), body)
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
		}
		if err := json.Unmarshal(payload, &chunk); err != nil {
			return nil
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
