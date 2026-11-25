package aiconnect

import (
	"context"
	"fmt"
	"sort"
	"sync"
)

// Strategy selects how a request is distributed across connected AIs.
type Strategy string

const (
	// StrategyAuto picks the best verified profile and fails over on error.
	StrategyAuto Strategy = "auto"
	// StrategyChain tries candidates in priority order until one succeeds.
	StrategyChain Strategy = "chain"
	// StrategyFanout asks several agents in parallel and returns every answer.
	StrategyFanout Strategy = "fanout"
)

// OrchestrationRequest is a request plus a distribution strategy.
type OrchestrationRequest struct {
	Request
	Strategy  Strategy `json:"strategy,omitempty"`
	MaxAgents int      `json:"max_agents,omitempty"`
}

// AgentOutput is one agent's contribution to an orchestration.
type AgentOutput struct {
	ProfileID string `json:"profile_id"`
	State     State  `json:"state"`
	Text      string `json:"text,omitempty"`
	Error     string `json:"error,omitempty"`
	LatencyMS int64  `json:"latency_ms,omitempty"`
}

// Orchestration is the result of a routed or fan-out request. When several
// agents answered, Answer is the highest-ranked successful answer; the other
// answers are returned alongside it so a caller can compare them. ISI does not
// invent a consensus it did not compute.
type Orchestration struct {
	Strategy  Strategy      `json:"strategy"`
	Answer    string        `json:"answer,omitempty"`
	ProfileID string        `json:"profile_id,omitempty"`
	Outputs   []AgentOutput `json:"outputs"`
}

// Orchestrate distributes a request according to the strategy.
func (e *Engine) Orchestrate(ctx context.Context, req OrchestrationRequest) (*Orchestration, error) {
	strategy := req.Strategy
	switch strategy {
	case "", StrategyAuto:
		strategy = StrategyAuto
	case StrategyChain, StrategyFanout:
	default:
		return nil, fmt.Errorf("%w: unknown strategy %q", ErrInvalidRequest, strategy)
	}

	if strategy == StrategyFanout {
		return e.fanout(ctx, req)
	}

	result, err := e.Route(ctx, req.Request)
	if err != nil {
		return &Orchestration{Strategy: strategy, Outputs: []AgentOutput{}}, err
	}
	output := AgentOutput{ProfileID: result.ProfileID, State: result.State, LatencyMS: result.Response.LatencyMS}
	if result.Response != nil {
		output.Text = result.Response.Text
	}
	return &Orchestration{
		Strategy:  strategy,
		Answer:    output.Text,
		ProfileID: output.ProfileID,
		Outputs:   []AgentOutput{output},
	}, nil
}

func (e *Engine) fanout(ctx context.Context, req OrchestrationRequest) (*Orchestration, error) {
	maxAgents := req.MaxAgents
	if maxAgents <= 0 {
		maxAgents = 3
	}

	var candidates []Profile
	for _, profile := range e.List() {
		if matchesRequirements(profile, req.Requirements) {
			candidates = append(candidates, profile)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		ri, rj := rank(candidates[i].State), rank(candidates[j].State)
		if ri != rj {
			return ri < rj
		}
		if candidates[i].Priority != candidates[j].Priority {
			return candidates[i].Priority < candidates[j].Priority
		}
		return candidates[i].ID < candidates[j].ID
	})
	if len(candidates) == 0 {
		return &Orchestration{Strategy: StrategyFanout, Outputs: []AgentOutput{}},
			fmt.Errorf("%w: no connected profile satisfies the request", ErrNotConnected)
	}
	if len(candidates) > maxAgents {
		candidates = candidates[:maxAgents]
	}

	outputs := make([]AgentOutput, len(candidates))
	var wg sync.WaitGroup
	for index, profile := range candidates {
		wg.Add(1)
		go func(index int, profile Profile) {
			defer wg.Done()
			result, err := e.Execute(ctx, profile.ID, req.Request)
			if err != nil {
				outputs[index] = AgentOutput{ProfileID: profile.ID, State: profile.State, Error: Redact(err.Error())}
				return
			}
			output := AgentOutput{ProfileID: profile.ID, State: result.State, LatencyMS: result.Response.LatencyMS}
			if result.Response != nil {
				output.Text = result.Response.Text
			}
			outputs[index] = output
		}(index, profile)
	}
	wg.Wait()

	orchestration := &Orchestration{Strategy: StrategyFanout, Outputs: outputs}
	for _, output := range outputs {
		if output.Error == "" && output.Text != "" {
			orchestration.Answer = output.Text
			orchestration.ProfileID = output.ProfileID
			return orchestration, nil
		}
	}
	return orchestration, fmt.Errorf("%w: every agent in the fan-out failed", ErrUnavailable)
}

// matchesRequirements is the single capability filter used by routing and
// fan-out, so both honour the same rules.
func matchesRequirements(p Profile, reqs Requirements) bool {
	if p.State != StateVerified && p.State != StateConnected {
		return false
	}
	if !p.Capabilities.TextGeneration {
		return false
	}
	if reqs.Model != "" && !profileOffersModel(p, reqs.Model) {
		return false
	}
	if reqs.Streaming && !p.Capabilities.Streaming {
		return false
	}
	if reqs.ToolCalling && !p.Capabilities.ToolCalling {
		return false
	}
	if reqs.MinContextSize > 0 && p.Capabilities.ContextWindow > 0 && p.Capabilities.ContextWindow < reqs.MinContextSize {
		return false
	}
	return true
}
