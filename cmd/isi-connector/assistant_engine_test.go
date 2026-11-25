package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"COS-Cybersecurity/runtime/aiconnect"
)

// stubModel is a real HTTP endpoint that speaks the OpenAI chat-completions
// contract. It lets the tests exercise the connection engine, routing, fan-out
// and verification without a vendor credential.
type stubModel struct {
	server *httptest.Server
	answer string

	mu      sync.Mutex
	systems []string
	prompts []string
	calls   int
}

func newStubModel(t *testing.T, answer string) *stubModel {
	t.Helper()
	stub := &stubModel{answer: answer}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"stub-1","context_length":32000}]}`))
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		system, prompt := "", ""
		for _, message := range body.Messages {
			switch message.Role {
			case "system":
				system = message.Content
			case "user":
				prompt = message.Content
			}
		}
		stub.mu.Lock()
		stub.calls++
		stub.systems = append(stub.systems, system)
		stub.prompts = append(stub.prompts, prompt)
		stub.mu.Unlock()

		payload, _ := json.Marshal(map[string]any{
			"model": "stub-1",
			"choices": []map[string]any{{
				"message":       map[string]any{"content": stub.answer},
				"finish_reason": "stop",
			}},
			"usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 10},
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	})
	stub.server = httptest.NewServer(mux)
	t.Cleanup(stub.server.Close)
	return stub
}

func (s *stubModel) lastRequest() (string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.prompts) == 0 {
		return "", ""
	}
	return s.systems[len(s.systems)-1], s.prompts[len(s.prompts)-1]
}

func (s *stubModel) requestCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *stubModel) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls, s.systems, s.prompts = 0, nil, nil
}

// verifiedStubs builds one engine with a profile per stub, connects and verifies
// each through the real adapter.
func verifiedStubs(t *testing.T, stubs map[string]*stubModel) *aiconnect.Engine {
	t.Helper()
	profiles := []aiconnect.Profile{}
	index := 0
	for id, stub := range stubs {
		index++
		profiles = append(profiles, aiconnect.Profile{
			ID:                  id,
			Name:                strings.ToUpper(id),
			Kind:                aiconnect.KindAPIProvider,
			Protocol:            aiconnect.ProtocolOpenAIChat,
			Endpoint:            stub.server.URL + "/v1",
			Model:               "stub-1",
			AuthMethods:         []aiconnect.AuthMethod{aiconnect.AuthAPIKey},
			RequiresCredentials: true,
			Capabilities:        aiconnect.Capabilities{TextGeneration: true, ContextWindow: 32000},
			Priority:            index,
		})
	}
	engine := aiconnect.NewEngine(
		aiconnect.WithStore(aiconnect.NewMemStore()),
		aiconnect.WithProfiles(profiles),
	)
	for id := range stubs {
		if _, err := engine.SetCredentials(context.Background(), id, map[string]string{aiconnect.FieldAPIKey: "stub-key"}); err != nil {
			t.Fatalf("credentials %s: %v", id, err)
		}
		if _, err := engine.Connect(context.Background(), id); err != nil {
			t.Fatalf("connect %s: %v", id, err)
		}
		profile, err := engine.Verify(context.Background(), id)
		if err != nil {
			t.Fatalf("verify %s: %v", id, err)
		}
		if profile.State != aiconnect.StateVerified {
			t.Fatalf("profile %s state = %s, want VERIFIED (reason %q)", id, profile.State, profile.StateReason)
		}
	}
	return engine
}

func bootstrapOwner(t *testing.T, h *apiHarness) string {
	t.Helper()
	if status, body := h.do(t, http.MethodPost, "/v1/auth/bootstrap", "", `{"email":"owner@omnibot.example","name":"Owner","password":"intelligence password"}`); status != http.StatusCreated {
		t.Fatalf("bootstrap: status %d body %v", status, body)
	}
	return h.login(t, "owner@omnibot.example", "intelligence password")
}

func replyOf(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	result, _ := body["result"].(map[string]any)
	reply, _ := result["reply"].(map[string]any)
	if reply == nil {
		t.Fatalf("no reply in %v", body)
	}
	return reply
}

// TestAssistantAnswersThroughARealModelConnection is the milestone's core proof:
// the operator's request is planned, tools read recorded evidence, a verified
// connection answers, and the answer is checked against that evidence.
func TestAssistantAnswersThroughARealModelConnection(t *testing.T) {
	stub := newStubModel(t, "The records show 0 open deals and no deal values are recorded.")
	h := newAPIHarnessWithEngine(t, verifiedStubs(t, map[string]*stubModel{"stub": stub}))
	owner := bootstrapOwner(t, h)
	workspaceID := createWorkspace(t, h, owner, "Intelligence Alpha")
	stub.reset()

	status, body := askAssistant(t, h, owner, workspaceID, `{"message":"Summarize the pipeline and the deals"}`)
	if status != http.StatusOK {
		t.Fatalf("ask: status %d body %v", status, body)
	}
	reply := replyOf(t, body)
	if mode, _ := reply["mode"].(string); mode != "answered" {
		t.Fatalf("mode = %q, want answered (%v)", mode, reply)
	}
	if profile, _ := reply["profile_id"].(string); profile != "stub" {
		t.Fatalf("profile = %q, want stub", profile)
	}
	if stub.requestCount() == 0 {
		t.Fatal("the stub model was never called")
	}
	system, prompt := stub.lastRequest()
	if !strings.Contains(system, "<PLAN>") || !strings.Contains(system, "<CONTEXT>") {
		t.Fatalf("system prompt is not grounded by a plan and context:\n%s", system)
	}
	if !strings.Contains(system, "workspace.pipeline") {
		t.Fatalf("planned tools missing from the prompt:\n%s", system)
	}
	if !strings.Contains(system, "Deals") {
		t.Fatalf("recorded evidence missing from the prompt:\n%s", system)
	}
	if !strings.Contains(prompt, "Operator: Summarize the pipeline") {
		t.Fatalf("operator request missing from the prompt:\n%s", prompt)
	}

	plan, _ := reply["plan"].(map[string]any)
	if intent, _ := plan["intent"].(string); intent != "pipeline" {
		t.Fatalf("intent = %q, want pipeline", intent)
	}
	tools, _ := reply["tools"].([]any)
	if len(tools) < 2 {
		t.Fatalf("tools = %v, want at least briefing and pipeline", reply["tools"])
	}
	for _, entry := range tools {
		item, _ := entry.(map[string]any)
		if ok, _ := item["ok"].(bool); !ok {
			t.Fatalf("tool failed: %v", item)
		}
	}
	verification, _ := reply["verification"].(map[string]any)
	if verdict, _ := verification["verdict"].(string); verdict != "verified" {
		t.Fatalf("verification = %v, want verified", verification)
	}
	text, _ := reply["text"].(string)
	if !strings.Contains(text, "0 open deals") {
		t.Fatalf("answer was not returned: %q", text)
	}
}

// TestAssistantFlagsFiguresWithNoRecordedSource keeps the verification honest: a
// model answer that invents a number is recorded as unsupported, not accepted.
func TestAssistantFlagsFiguresWithNoRecordedSource(t *testing.T) {
	stub := newStubModel(t, "Revenue is USD 99,000 and we signed 17 contracts.")
	h := newAPIHarnessWithEngine(t, verifiedStubs(t, map[string]*stubModel{"stub": stub}))
	owner := bootstrapOwner(t, h)
	workspaceID := createWorkspace(t, h, owner, "Verification Alpha")

	status, body := askAssistant(t, h, owner, workspaceID, `{"message":"Summarize the pipeline"}`)
	if status != http.StatusOK {
		t.Fatalf("ask: status %d body %v", status, body)
	}
	reply := replyOf(t, body)
	verification, _ := reply["verification"].(map[string]any)
	if verdict, _ := verification["verdict"].(string); verdict != "unsupported" {
		t.Fatalf("verification = %v, want unsupported", verification)
	}
	unsupported, _ := verification["unsupported"].([]any)
	if len(unsupported) == 0 {
		t.Fatalf("no unsupported figures recorded: %v", verification)
	}
}

// TestAssistantPanelConsultsSeveralModelsAndSynthesizes exercises multi-model
// coordination: fan-out to every verified profile, then one synthesis call.
func TestAssistantPanelConsultsSeveralModelsAndSynthesizes(t *testing.T) {
	first := newStubModel(t, "Candidate one: the pipeline has no recorded values.")
	second := newStubModel(t, "Candidate two: no deals have values either.")
	h := newAPIHarnessWithEngine(t, verifiedStubs(t, map[string]*stubModel{
		"alpha": first,
		"beta":  second,
	}))
	owner := bootstrapOwner(t, h)
	workspaceID := createWorkspace(t, h, owner, "Panel Alpha")
	first.reset()
	second.reset()

	status, body := askAssistant(t, h, owner, workspaceID, `{"message":"Compare the pipeline across multiple models","strategy":"panel"}`)
	if status != http.StatusOK {
		t.Fatalf("ask: status %d body %v", status, body)
	}
	reply := replyOf(t, body)
	panel, _ := reply["panel"].([]any)
	if len(panel) < 2 {
		t.Fatalf("panel = %v, want two consulted models", reply["panel"])
	}
	if synthesized, _ := reply["synthesized"].(bool); !synthesized {
		t.Fatalf("panel answer was not synthesized: %v", reply)
	}
	if first.requestCount() == 0 || second.requestCount() == 0 {
		t.Fatalf("a panel member was not called: alpha=%d beta=%d", first.requestCount(), second.requestCount())
	}
	if first.requestCount()+second.requestCount() < 3 {
		t.Fatalf("expected fan-out plus a synthesis call, got %d calls", first.requestCount()+second.requestCount())
	}
	// The synthesis prompt must carry the candidates.
	_, prompt := first.lastRequest()
	if !strings.Contains(prompt, "Candidate") {
		// The synthesis call may have gone to beta; check both.
		_, other := second.lastRequest()
		if !strings.Contains(other, "Candidate") {
			t.Fatalf("synthesis prompt did not include candidate answers:\n%s\n%s", prompt, other)
		}
	}
	plan, _ := reply["plan"].(map[string]any)
	if strategy, _ := plan["strategy"].(string); strategy != "panel" {
		t.Fatalf("plan strategy = %q, want panel", strategy)
	}
}

// TestAssistantRoutesToTheVerifiedConnectionWhenOthersAreDown proves selection:
// only the verified profile may answer.
func TestAssistantDoesNotUseAnUnverifiedConnection(t *testing.T) {
	stub := newStubModel(t, "This answer must not be used.")
	engine := verifiedStubs(t, map[string]*stubModel{"stub": stub})

	offline := aiconnect.Profile{
		ID: "offline", Name: "Offline", Kind: aiconnect.KindAPIProvider,
		Protocol: aiconnect.ProtocolOpenAIChat, Endpoint: "http://127.0.0.1:1/v1", Model: "none",
		AuthMethods: []aiconnect.AuthMethod{aiconnect.AuthNone}, RequiresCredentials: false,
		Capabilities: aiconnect.Capabilities{TextGeneration: true}, Priority: 1,
	}
	if err := engine.Register(offline); err != nil {
		t.Fatalf("register offline: %v", err)
	}

	h := newAPIHarnessWithEngine(t, engine)
	owner := bootstrapOwner(t, h)
	workspaceID := createWorkspace(t, h, owner, "Routing Alpha")
	stub.reset()
	status, body := askAssistant(t, h, owner, workspaceID, `{"message":"Summarize the pipeline"}`)
	if status != http.StatusOK {
		t.Fatalf("ask: status %d body %v", status, body)
	}
	reply := replyOf(t, body)
	if profile, _ := reply["profile_id"].(string); profile != "stub" {
		t.Fatalf("profile = %q, want the verified stub", profile)
	}
}
