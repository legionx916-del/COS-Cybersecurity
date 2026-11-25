package aiconnect

import (
	"context"
	"sync"
	"time"
)

// DiscoveryCandidate is one place a local AI service might be listening. These
// are probes, not assumptions: a candidate is only reported as available when
// its own protocol answered.
type DiscoveryCandidate struct {
	ID       string
	Name     string
	Protocol string
	Endpoint string
}

// LocalCandidates covers the runtimes ISI can discover without configuration.
func LocalCandidates() []DiscoveryCandidate {
	return []DiscoveryCandidate{
		{ID: "ollama", Name: "Ollama", Protocol: ProtocolOllama, Endpoint: "http://127.0.0.1:11434"},
		{ID: "lmstudio", Name: "LM Studio", Protocol: ProtocolOpenAIChat, Endpoint: "http://127.0.0.1:1234/v1"},
		{ID: "llama-cpp", Name: "llama.cpp server", Protocol: ProtocolOpenAIChat, Endpoint: "http://127.0.0.1:8080/v1"},
		{ID: "vllm", Name: "vLLM", Protocol: ProtocolOpenAIChat, Endpoint: "http://127.0.0.1:8000/v1"},
		{ID: "text-generation-webui", Name: "text-generation-webui", Protocol: ProtocolOpenAIChat, Endpoint: "http://127.0.0.1:5000/v1"},
	}
}

// DiscoveredService reports the outcome of one discovery probe.
type DiscoveredService struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Protocol  string   `json:"protocol"`
	Endpoint  string   `json:"endpoint"`
	Available bool     `json:"available"`
	Models    []string `json:"models,omitempty"`
	Detail    string   `json:"detail,omitempty"`
	Adopted   bool     `json:"adopted"`
}

// Discover probes every candidate concurrently. A responding service becomes a
// DISCOVERED profile with its endpoint filled in; it is never marked CONNECTED,
// because discovery is not a connection.
func (e *Engine) Discover(ctx context.Context) []DiscoveredService {
	candidates := e.candidates
	results := make([]DiscoveredService, len(candidates))

	var wg sync.WaitGroup
	for index, candidate := range candidates {
		wg.Add(1)
		go func(index int, candidate DiscoveryCandidate) {
			defer wg.Done()
			results[index] = e.probeCandidate(ctx, candidate)
		}(index, candidate)
	}
	wg.Wait()
	return results
}

func (e *Engine) probeCandidate(ctx context.Context, candidate DiscoveryCandidate) DiscoveredService {
	result := DiscoveredService{
		ID:       candidate.ID,
		Name:     candidate.Name,
		Protocol: candidate.Protocol,
		Endpoint: candidate.Endpoint,
	}

	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	probeProfile := Profile{
		ID:           candidate.ID,
		Name:         candidate.Name,
		Kind:         KindLocalRuntime,
		Protocol:     candidate.Protocol,
		Endpoint:     candidate.Endpoint,
		AuthMethods:  []AuthMethod{AuthNone},
		Capabilities: Capabilities{TextGeneration: true},
		State:        StateDiscovered,
	}
	adapter, ok := lookupAdapter(candidate.Protocol, e.client)
	if !ok {
		result.Detail = "no adapter registered for protocol " + candidate.Protocol
		return result
	}

	discovery, err := adapter.Probe(probeCtx, &probeProfile, nil)
	if err != nil {
		result.Detail = Redact(err.Error())
		return result
	}
	result.Available = true
	if discovery != nil {
		result.Models = discovery.Models
	}

	ent, err := e.lookup(candidate.ID)
	if err != nil {
		return result
	}
	ent.mu.Lock()
	if ent.profile.Endpoint == "" {
		ent.profile.Endpoint = candidate.Endpoint
		ent.profile.State = StateDiscovered
		ent.profile.StateReason = "discovered by local scan; connect to establish a real connection"
		result.Adopted = true
	}
	if len(result.Models) > 0 {
		ent.profile.Models = append([]string(nil), result.Models...)
		if ent.profile.Model == "" {
			ent.profile.Model = result.Models[0]
		}
	}
	ent.mu.Unlock()

	if result.Adopted {
		e.persistConfigs()
	}
	return result
}
