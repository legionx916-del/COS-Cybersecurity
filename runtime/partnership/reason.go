package partnership

import (
	"context"
	"errors"
	"strings"

	"COS-Cybersecurity/runtime/aiconnect"
)

// Reasoner is the AI dependency of the module. It is an interface so the
// research and drafting pipelines work when no AI backend is connected (they
// fall back to an explicitly labelled deterministic method) and so tests can
// exercise the validation rules without a vendor.
type Reasoner interface {
	Name() string
	Complete(ctx context.Context, prompt string) (string, error)
}

// EngineReasoner runs prompts through the Universal AI Connection Engine, so
// partnership work uses the same discovery, routing and verification rules as
// every other ISI capability.
type EngineReasoner struct {
	engine   *aiconnect.Engine
	strategy aiconnect.Strategy
	profile  string
}

// NewEngineReasoner routes partnership prompts through the orchestrator.
func NewEngineReasoner(engine *aiconnect.Engine) *EngineReasoner {
	return &EngineReasoner{engine: engine, strategy: aiconnect.StrategyAuto}
}

// WithProfile pins the reasoner to one verified profile.
func (r *EngineReasoner) WithProfile(profile string) *EngineReasoner {
	r.profile = strings.TrimSpace(profile)
	return r
}

// WithStrategy selects auto, chain or fanout routing.
func (r *EngineReasoner) WithStrategy(strategy aiconnect.Strategy) *EngineReasoner {
	r.strategy = strategy
	return r
}

func (r *EngineReasoner) Name() string { return "isi-orchestrator" }

func (r *EngineReasoner) Complete(ctx context.Context, prompt string) (string, error) {
	if r == nil || r.engine == nil {
		return "", errors.New("no AI backend is attached")
	}
	request := aiconnect.Request{Prompt: prompt}
	if r.profile != "" {
		request.Profile = r.profile
	}
	strategy := r.strategy
	if strategy == "" {
		strategy = aiconnect.StrategyAuto
	}
	result, err := r.engine.Orchestrate(ctx, aiconnect.OrchestrationRequest{Request: request, Strategy: strategy})
	if err != nil {
		return "", err
	}
	if result == nil || strings.TrimSpace(result.Answer) == "" {
		return "", errors.New("orchestrator returned an empty answer")
	}
	return result.Answer, nil
}

// extractJSON returns the outermost JSON object in a model answer, tolerating
// prose or code fences around it.
func extractJSON(text string) (string, bool) {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return "", false
	}
	return text[start : end+1], true
}
