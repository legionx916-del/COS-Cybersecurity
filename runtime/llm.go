package runtime

import (
	"context"
	"time"

	"COS-Cybersecurity/runtime/aiconnect"
	"COS-Cybersecurity/runtime/providers"
)

// Req and Res are kept for callers that were written against the old local
// Ollama bridge.
type Req struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
}

type Res struct {
	Response string `json:"response"`
}

// Call routes a prompt to the configured local runtime through the connection
// engine. It no longer posts blindly to port 11434: an unreachable or
// unconfigured runtime is reported as unavailable, never as an empty answer.
func Call(model, prompt string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	result, err := providers.Default().Execute(ctx, "ollama", aiconnect.Request{Model: model, Prompt: prompt})
	if err != nil {
		return model + ": unavailable (" + err.Error() + ")"
	}
	if result == nil || result.Response == nil {
		return model + ": unavailable (engine returned no response)"
	}
	return result.Response.Text
}
