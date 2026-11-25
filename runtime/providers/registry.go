package providers

import (
	"context"
	"fmt"
	"sync"

	"COS-Cybersecurity/runtime/aiconnect"
)

var (
	defaultOnce   sync.Once
	defaultEngine *aiconnect.Engine
)

// Default returns the process-wide connection engine shared by the legacy
// provider names. Credentials come from the encrypted store configured by the
// ISI connector (see cmd/isi-connector).
func Default() *aiconnect.Engine {
	defaultOnce.Do(func() {
		defaultEngine = aiconnect.NewEngine()
	})
	return defaultEngine
}

// Use replaces the process-wide engine. It is intended for hosts that build
// their own engine with a credential store.
func Use(engine *aiconnect.Engine) {
	defaultOnce.Do(func() {})
	defaultEngine = engine
}

// registryIDs are the provider names that existed before the engine. Keeping
// them means persisted references still resolve; they now report real
// connection state instead of echoing the prompt back as a fake completion.
var registryIDs = []string{
	"crewai-online",
	"swarm-online",
	"autogen-online",
	"swarm-local",
	"cursor",
	"gemini",
	"copilot",
	"kimi",
	"hermes",
	"claude-code",
	"codex",
	"opencode",
}

// NewRegistry returns every legacy provider backed by the shared engine.
func NewRegistry() []Provider { return NewRegistryWith(Default()) }

// NewRegistryWith returns every legacy provider backed by a specific engine.
func NewRegistryWith(engine *aiconnect.Engine) []Provider {
	if engine == nil {
		engine = Default()
	}
	out := make([]Provider, 0, len(registryIDs))
	for _, id := range registryIDs {
		out = append(out, newEngineProvider(engine, id))
	}
	return out
}

// engineProvider routes a legacy call through the connection engine. A profile
// that is not connected returns an error — never a fabricated answer.
type engineProvider struct {
	id     string
	engine *aiconnect.Engine
}

func newEngineProvider(engine *aiconnect.Engine, id string) Provider {
	if engine == nil {
		engine = Default()
	}
	return &engineProvider{id: id, engine: engine}
}

func (p *engineProvider) Name() string { return p.id }

func (p *engineProvider) Execute(prompt string) (string, error) {
	result, err := p.engine.Execute(context.Background(), p.id, aiconnect.Request{Prompt: prompt})
	if err != nil {
		return "", fmt.Errorf("%s: %w", p.id, err)
	}
	if result == nil || result.Response == nil {
		return "", fmt.Errorf("%s: engine returned no response", p.id)
	}
	return result.Response.Text, nil
}

// Connected reports whether the provider currently has a verified or connected
// profile, so callers can choose a fallback instead of guessing.
func (p *engineProvider) Connected() bool {
	profile, err := p.engine.Get(p.id)
	if err != nil {
		return false
	}
	return profile.State == aiconnect.StateConnected || profile.State == aiconnect.StateVerified
}
