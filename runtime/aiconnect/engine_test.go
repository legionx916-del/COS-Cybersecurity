package aiconnect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// ---------------------------------------------------------------- test doubles

func writeJSONBody(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func requireBearer(w http.ResponseWriter, r *http.Request, token string) bool {
	if r.Header.Get("Authorization") != "Bearer "+token {
		writeJSONBody(w, http.StatusUnauthorized, map[string]any{
			"error": map[string]any{"message": "Incorrect API key provided: " + r.Header.Get("Authorization")},
		})
		return false
	}
	return true
}

// fakeOpenAI implements the documented OpenAI chat contract.
func fakeOpenAI(t *testing.T, key string, healthy *atomic.Bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		if !requireBearer(w, r, key) {
			return
		}
		if healthy != nil && !healthy.Load() {
			http.Error(w, `{"error":{"message":"upstream unavailable"}}`, http.StatusBadGateway)
			return
		}
		writeJSONBody(w, http.StatusOK, map[string]any{
			"data": []map[string]any{{"id": "test-model", "context_length": 32000}},
		})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if !requireBearer(w, r, key) {
			return
		}
		if healthy != nil && !healthy.Load() {
			http.Error(w, `{"error":{"message":"upstream unavailable"}}`, http.StatusBadGateway)
			return
		}
		var body struct {
			Stream bool `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"rea\"}}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"dy\"}}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		writeJSONBody(w, http.StatusOK, map[string]any{
			"model":   "test-model",
			"choices": []map[string]any{{"message": map[string]any{"content": "ready"}}},
			"usage":   map[string]any{"prompt_tokens": 3, "completion_tokens": 1},
		})
	})
	return httptest.NewServer(mux)
}

// fakeOllama implements the documented Ollama chat contract and requires no key.
func fakeOllama(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tags", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONBody(w, http.StatusOK, map[string]any{
			"models": []map[string]any{{"name": "llama3.2:latest"}},
		})
	})
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Stream bool `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Stream {
			w.Header().Set("Content-Type", "application/x-ndjson")
			fmt.Fprintln(w, `{"message":{"content":"ok"},"done":false}`)
			fmt.Fprintln(w, `{"message":{"content":""},"done":true}`)
			return
		}
		writeJSONBody(w, http.StatusOK, map[string]any{
			"model":             "llama3.2:latest",
			"message":           map[string]any{"role": "assistant", "content": "local answer"},
			"done":              true,
			"prompt_eval_count": 4,
			"eval_count":        2,
		})
	})
	return httptest.NewServer(mux)
}

func openAIProfile(endpoint string) Profile {
	return Profile{
		ID:                  "test-openai",
		Name:                "Test OpenAI-compatible",
		Kind:                KindAPIProvider,
		Protocol:            ProtocolOpenAIChat,
		Endpoint:            endpoint,
		Model:               "test-model",
		AuthMethods:         []AuthMethod{AuthAPIKey},
		RequiresCredentials: true,
		Capabilities:        Capabilities{TextGeneration: true, Streaming: true, ContextWindow: 32000},
		State:               StateDiscovered,
	}
}

func newTestEngine(profiles ...Profile) *Engine {
	return NewEngine(WithProfiles(profiles), WithStore(NewMemStore()))
}

// ---------------------------------------------------------------------- tests

// Acceptance: an API-key provider works using a key supplied by the user.
func TestAPIKeyProviderUsesUserSuppliedKey(t *testing.T) {
	const key = "sk-test-user-supplied-123456"
	server := fakeOpenAI(t, key, nil)
	defer server.Close()

	engine := newTestEngine(openAIProfile(server.URL + "/v1"))

	profile, err := engine.Connect(context.Background(), "test-openai")
	if !errors.Is(err, ErrCredentialsRequired) {
		t.Fatalf("connect without a key: want ErrCredentialsRequired, got %v", err)
	}
	if profile.State != StateAuthRequired {
		t.Fatalf("state after connect without key = %s, want AUTH_REQUIRED", profile.State)
	}

	profile, err = engine.SetCredentials(context.Background(), "test-openai", map[string]string{FieldAPIKey: key})
	if err != nil {
		t.Fatalf("SetCredentials: %v", err)
	}
	if profile.State != StateConnected {
		t.Fatalf("state after credentials = %s (%s), want CONNECTED", profile.State, profile.StateReason)
	}
	if len(profile.Models) != 1 || profile.Models[0] != "test-model" {
		t.Fatalf("discovered models = %v, want [test-model]", profile.Models)
	}
	if !profile.Credential.Configured || profile.Credential.Fingerprint == "" {
		t.Fatalf("credential status not recorded: %+v", profile.Credential)
	}
	if strings.Contains(fmt.Sprint(profile.Credential.Fields), key) {
		t.Fatal("credential status leaked the key")
	}

	verified, err := engine.Verify(context.Background(), "test-openai")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if verified.State != StateVerified {
		t.Fatalf("state after verify = %s, want VERIFIED", verified.State)
	}
	if verified.Verification == nil {
		t.Fatal("verification report missing")
	}
	if !contains(verified.Verification.Tested, "generate") || !contains(verified.Verification.Tested, "streaming") {
		t.Fatalf("tested capabilities = %v, want generate and streaming", verified.Verification.Tested)
	}
	if !verified.Verification.StreamingOK {
		t.Fatal("streaming was declared but not verified")
	}

	result, err := engine.Execute(context.Background(), "test-openai", Request{Prompt: "hello"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if result.Response.Text != "ready" {
		t.Fatalf("response text = %q, want ready", result.Response.Text)
	}
	if result.State != StateVerified {
		t.Fatalf("result state = %s, want VERIFIED", result.State)
	}
}

// Acceptance: failed connections never appear as successful.
func TestRejectedKeyIsAuthFailedNotConnected(t *testing.T) {
	const goodKey = "sk-good-key-abcdef"
	const badKey = "sk-bad-key-do-not-echo-this"
	server := fakeOpenAI(t, goodKey, nil)
	defer server.Close()

	engine := newTestEngine(openAIProfile(server.URL + "/v1"))
	profile, err := engine.SetCredentials(context.Background(), "test-openai", map[string]string{FieldAPIKey: badKey})
	if err == nil {
		t.Fatal("SetCredentials with a rejected key returned no error")
	}
	if profile.State != StateAuthFailed {
		t.Fatalf("state = %s, want AUTH_FAILED", profile.State)
	}
	if strings.Contains(profile.StateReason, badKey) || strings.Contains(err.Error(), badKey) {
		t.Fatalf("the rejected key was echoed back: state=%q err=%q", profile.StateReason, err.Error())
	}
	if _, execErr := engine.Execute(context.Background(), "test-openai", Request{Prompt: "hi"}); !errors.Is(execErr, ErrNotConnected) {
		t.Fatalf("Execute on AUTH_FAILED profile: want ErrNotConnected, got %v", execErr)
	}
	if _, verifyErr := engine.Verify(context.Background(), "test-openai"); !errors.Is(verifyErr, ErrNotConnected) {
		t.Fatalf("Verify on AUTH_FAILED profile: want ErrNotConnected, got %v", verifyErr)
	}
}

// Acceptance: a local Ollama instance connects without a cloud API key.
func TestOllamaConnectsWithoutKey(t *testing.T) {
	server := fakeOllama(t)
	defer server.Close()

	engine := newTestEngine(Profile{
		ID: "ollama-test", Name: "Ollama", Kind: KindLocalRuntime, Protocol: ProtocolOllama,
		Endpoint: server.URL, AuthMethods: []AuthMethod{AuthNone}, RequiresCredentials: false,
		Capabilities: Capabilities{TextGeneration: true, Streaming: true}, State: StateDiscovered,
	})

	profile, err := engine.Connect(context.Background(), "ollama-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if profile.State != StateConnected {
		t.Fatalf("state = %s, want CONNECTED", profile.State)
	}
	if profile.Credential.Configured {
		t.Fatal("Ollama connect required/created a credential")
	}
	if len(profile.Models) == 0 {
		t.Fatal("Ollama model list was not discovered")
	}

	verified, err := engine.Verify(context.Background(), "ollama-test")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if verified.State != StateVerified || !verified.Verification.StreamingOK {
		t.Fatalf("Ollama verification incomplete: state=%s report=%+v", verified.State, verified.Verification)
	}

	result, err := engine.Execute(context.Background(), "ollama-test", Request{Prompt: "hi"})
	if err != nil || result.Response.Text != "local answer" {
		t.Fatalf("Execute: %+v %v", result, err)
	}
}

// Acceptance: an OAuth provider works without requiring a separate API key.
func TestOAuthRefreshTokenWithoutAPIKey(t *testing.T) {
	const delegated = "delegated-access-token-xyz"
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "refresh-abc" {
			writeJSONBody(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
			return
		}
		writeJSONBody(w, http.StatusOK, map[string]any{"access_token": delegated, "token_type": "Bearer", "expires_in": 3600})
	}))
	defer tokenServer.Close()

	resource := fakeOpenAI(t, delegated, nil)
	defer resource.Close()

	engine := newTestEngine(Profile{
		ID: "oauth-test", Name: "OAuth resource", Kind: KindOAuth, Protocol: ProtocolOAuthOpenAI,
		Endpoint: resource.URL + "/v1", Model: "test-model",
		AuthMethods: []AuthMethod{AuthOAuth2}, RequiresCredentials: true,
		Capabilities: Capabilities{TextGeneration: true, Streaming: true}, State: StateDiscovered,
	})

	profile, err := engine.SetCredentials(context.Background(), "oauth-test", map[string]string{
		FieldRefreshToken: "refresh-abc",
		FieldClientID:     "client-abc",
		FieldTokenURL:     tokenServer.URL,
	})
	if err != nil {
		t.Fatalf("OAuth connect: %v", err)
	}
	if profile.State != StateConnected {
		t.Fatalf("state = %s (%s), want CONNECTED", profile.State, profile.StateReason)
	}
	if profile.Credential.Configured && contains(profile.Credential.Fields, FieldAPIKey) {
		t.Fatal("OAuth connection required an API key field")
	}

	verified, err := engine.Verify(context.Background(), "oauth-test")
	if err != nil {
		t.Fatalf("OAuth verify: %v", err)
	}
	if verified.State != StateVerified {
		t.Fatalf("state after verify = %s, want VERIFIED", verified.State)
	}
}

// Acceptance: an MCP server connects using its supported authentication method.
func TestMCPBearerAuthAndTools(t *testing.T) {
	const token = "mcp-bearer-token-123"
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var call struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&call)
		if call.Method == "notifications/initialized" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := map[string]any{}
		switch call.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": "2025-06-18",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "fake-mcp", "version": "1.0"},
			}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{{"name": "echo"}}}
		case "tools/call":
			text, _ := call.Params["arguments"].(map[string]any)["text"].(string)
			result = map[string]any{
				"content": []map[string]any{{"type": "text", "text": "echo:" + text}},
				"isError": false,
			}
		default:
			writeJSONBody(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": call.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
			return
		}
		writeJSONBody(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": call.ID, "result": result})
	}))
	defer mcp.Close()

	engine := newTestEngine(Profile{
		ID: "mcp-test", Name: "MCP", Kind: KindMCP, Protocol: ProtocolMCP, Endpoint: mcp.URL,
		AuthMethods: []AuthMethod{AuthBearer}, RequiresCredentials: true,
		Capabilities: Capabilities{ToolCalling: true}, State: StateDiscovered,
	})

	unauthorised, err := engine.Connect(context.Background(), "mcp-test")
	if !errors.Is(err, ErrCredentialsRequired) {
		t.Fatalf("connect without token: want ErrCredentialsRequired, got %v", err)
	}
	if unauthorised.State != StateAuthRequired {
		t.Fatalf("state = %s, want AUTH_REQUIRED", unauthorised.State)
	}

	connected, err := engine.SetCredentials(context.Background(), "mcp-test", map[string]string{FieldToken: token})
	if err != nil {
		t.Fatalf("MCP connect: %v", err)
	}
	if connected.State != StateConnected {
		t.Fatalf("state = %s (%s), want CONNECTED", connected.State, connected.StateReason)
	}
	if len(connected.Tools) != 1 || connected.Tools[0] != "echo" {
		t.Fatalf("tools = %v, want [echo]", connected.Tools)
	}

	verified, err := engine.Verify(context.Background(), "mcp-test")
	if err != nil {
		t.Fatalf("MCP verify: %v", err)
	}
	if verified.State != StateVerified || !verified.Verification.ToolsOK {
		t.Fatalf("MCP verification: state=%s report=%+v", verified.State, verified.Verification)
	}

	toolResult, err := engine.CallTool(context.Background(), "mcp-test", "echo", map[string]any{"text": "ping"})
	if err != nil || toolResult.Text != "echo:ping" {
		t.Fatalf("CallTool = %+v, %v", toolResult, err)
	}

	if _, err := engine.Execute(context.Background(), "mcp-test", Request{Prompt: "hi"}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Execute on MCP: want ErrUnsupported, got %v", err)
	}
}

// Acceptance: an A2A agent connects using its supported authentication method.
func TestA2AAgentCardAndMessageSend(t *testing.T) {
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/.well-known/agent.json":
			writeJSONBody(w, http.StatusOK, map[string]any{
				"name": "Fake Research Agent", "version": "1.0",
				"capabilities": map[string]any{"streaming": false},
				"skills":       []map[string]any{{"id": "summarise", "name": "Summarise"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/":
			var call struct {
				ID any `json:"id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&call)
			writeJSONBody(w, http.StatusOK, map[string]any{
				"jsonrpc": "2.0", "id": call.ID,
				"result": map[string]any{
					"kind": "task",
					"artifacts": []map[string]any{{
						"parts": []map[string]any{{"kind": "text", "text": "agent says ready"}},
					}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer agent.Close()

	engine := newTestEngine(Profile{
		ID: "a2a-test", Name: "A2A", Kind: KindA2A, Protocol: ProtocolA2A, Endpoint: agent.URL,
		AuthMethods: []AuthMethod{AuthNone}, RequiresCredentials: false,
		Capabilities: Capabilities{TextGeneration: true}, State: StateDiscovered,
	})

	connected, err := engine.Connect(context.Background(), "a2a-test")
	if err != nil {
		t.Fatalf("A2A connect: %v", err)
	}
	if connected.AgentCard == nil || connected.AgentCard.Name != "Fake Research Agent" {
		t.Fatalf("agent card not negotiated: %+v", connected.AgentCard)
	}

	verified, err := engine.Verify(context.Background(), "a2a-test")
	if err != nil {
		t.Fatalf("A2A verify: %v", err)
	}
	if verified.State != StateVerified {
		t.Fatalf("state = %s (%s), want VERIFIED", verified.State, verified.StateReason)
	}

	result, err := engine.Execute(context.Background(), "a2a-test", Request{Prompt: "hi"})
	if err != nil || result.Response.Text != "agent says ready" {
		t.Fatalf("A2A execute = %+v, %v", result, err)
	}
}

// Acceptance: unsupported authentication is reported honestly.
func TestUnsupportedConnectionsAreReportedHonestly(t *testing.T) {
	engine := NewEngine(WithStore(NewMemStore()))

	for _, id := range []string{"cursor", "claude-code", "browser-integration", "webhook"} {
		profile, err := engine.Get(id)
		if err != nil {
			t.Fatalf("profile %s missing: %v", id, err)
		}
		if profile.State != StateUnsupported {
			t.Fatalf("%s state = %s, want UNSUPPORTED", id, profile.State)
		}
		if profile.StateReason == "" {
			t.Fatalf("%s has no explanation for being unsupported", id)
		}
		if _, connectErr := engine.Connect(context.Background(), id); !errors.Is(connectErr, ErrUnsupported) {
			t.Fatalf("%s connect: want ErrUnsupported, got %v", id, connectErr)
		}
		if _, credErr := engine.SetCredentials(context.Background(), id, map[string]string{FieldAPIKey: "anything"}); !errors.Is(credErr, ErrUnsupported) {
			t.Fatalf("%s SetCredentials: want ErrUnsupported, got %v", id, credErr)
		}
	}
}

func TestExecuteRequiresAConnection(t *testing.T) {
	server := fakeOpenAI(t, "sk-key", nil)
	defer server.Close()
	engine := newTestEngine(openAIProfile(server.URL + "/v1"))

	if _, err := engine.Execute(context.Background(), "test-openai", Request{Prompt: "hi"}); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("execute before connect: want ErrNotConnected, got %v", err)
	}
}

// Acceptance: existing routing keeps working, and requirements are respected.
func TestRoutingPrefersVerifiedAndHonoursRequirements(t *testing.T) {
	key := "sk-route-key"
	primary := fakeOpenAI(t, key, nil)
	defer primary.Close()

	engine := newTestEngine(
		Profile{
			ID: "verified", Name: "Verified", Kind: KindAPIProvider, Protocol: ProtocolOpenAIChat,
			Endpoint: primary.URL + "/v1", Model: "test-model", AuthMethods: []AuthMethod{AuthAPIKey},
			RequiresCredentials: true, Capabilities: Capabilities{TextGeneration: true, Streaming: true}, Priority: 10,
			State: StateDiscovered,
		},
		Profile{
			ID: "connected", Name: "Connected", Kind: KindAPIProvider, Protocol: ProtocolOpenAIChat,
			Endpoint: primary.URL + "/v1", Model: "test-model", AuthMethods: []AuthMethod{AuthAPIKey},
			RequiresCredentials: true, Capabilities: Capabilities{TextGeneration: true}, Priority: 1,
			State: StateDiscovered,
		},
	)
	for _, id := range []string{"verified", "connected"} {
		if _, err := engine.SetCredentials(context.Background(), id, map[string]string{FieldAPIKey: key}); err != nil {
			t.Fatalf("connect %s: %v", id, err)
		}
	}
	if _, err := engine.Verify(context.Background(), "verified"); err != nil {
		t.Fatalf("verify: %v", err)
	}

	result, err := engine.Route(context.Background(), Request{Prompt: "hi"})
	if err != nil {
		t.Fatalf("Route: %v", err)
	}
	if result.ProfileID != "verified" {
		t.Fatalf("routed to %s, want the verified profile", result.ProfileID)
	}

	result, err = engine.Route(context.Background(), Request{Prompt: "hi", Requirements: Requirements{Streaming: true}})
	if err != nil || result.ProfileID != "verified" {
		t.Fatalf("streaming route = %+v, %v", result, err)
	}

	if _, err := engine.Route(context.Background(), Request{Prompt: "hi", Requirements: Requirements{MinContextSize: 512000}}); err == nil {
		t.Fatal("routing ignored a context requirement no profile can meet")
	}
}

func TestReconnectRecoversAfterOutage(t *testing.T) {
	key := "sk-recovery-key"
	healthy := &atomic.Bool{}
	server := fakeOpenAI(t, key, healthy)
	defer server.Close()

	engine := newTestEngine(openAIProfile(server.URL + "/v1"))
	if _, err := engine.SetCredentials(context.Background(), "test-openai", map[string]string{FieldAPIKey: key}); err == nil {
		t.Fatal("expected the first connection to fail while the upstream is unhealthy")
	}
	outage, _ := engine.Get("test-openai")
	if outage.State != StateUnavailable {
		t.Fatalf("state during outage = %s, want UNAVAILABLE", outage.State)
	}

	healthy.Store(true)
	results := engine.Reconnect(context.Background())
	if len(results) != 1 {
		t.Fatalf("reconnect attempts = %d, want 1", len(results))
	}
	if results[0].To != StateConnected {
		t.Fatalf("reconnect result = %+v, want CONNECTED", results[0])
	}
}

func TestCredentialStoreEncryptsAtRest(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	masterKey, err := LoadOrCreateMasterKey("", keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat key: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("master key mode = %o, want 600", perm)
	}

	storePath := filepath.Join(dir, "credentials.enc.json")
	store, err := NewFileStore(storePath, masterKey)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	const secret = "test-secret-value-that-must-not-appear-on-disk"
	if err := store.Save(Credential{ProfileID: "openai", Values: map[string]string{FieldAPIKey: secret}}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	raw, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatal("credential plaintext is present in the store file")
	}
	if strings.Contains(string(raw), "api_key") {
		t.Fatal("credential field names are visible in the store file")
	}
	if perm := mustStat(t, storePath).Mode().Perm(); perm != 0o600 {
		t.Fatalf("store mode = %o, want 600", perm)
	}

	loaded, found, err := store.Load("openai")
	if err != nil || !found {
		t.Fatalf("Load: found=%v err=%v", found, err)
	}
	if loaded.Values[FieldAPIKey] != secret {
		t.Fatal("round-tripped credential does not match")
	}

	otherKey, err := LoadOrCreateMasterKey("", filepath.Join(dir, "other.key"))
	if err != nil {
		t.Fatalf("second key: %v", err)
	}
	wrongStore, err := NewFileStore(storePath, otherKey)
	if err != nil {
		t.Fatalf("wrong-key store: %v", err)
	}
	if _, _, err := wrongStore.Load("openai"); err == nil {
		t.Fatal("store decrypted with the wrong master key")
	}
}

func TestConfigurationPersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	store, err := NewFileConfigStore(path)
	if err != nil {
		t.Fatalf("NewFileConfigStore: %v", err)
	}

	first := NewEngine(WithProfiles([]Profile{openAIProfile("")}), WithConfigStore(store))
	if _, err := first.Configure("test-openai", ProfileConfig{
		Endpoint: "http://127.0.0.1:9999/v1",
		Model:    "chosen-model",
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}

	second := NewEngine(WithProfiles([]Profile{openAIProfile("")}), WithConfigStore(store))
	restored, err := second.Get("test-openai")
	if err != nil {
		t.Fatalf("Get after restart: %v", err)
	}
	if restored.Endpoint != "http://127.0.0.1:9999/v1" || restored.Model != "chosen-model" {
		t.Fatalf("configuration not restored: endpoint=%q model=%q", restored.Endpoint, restored.Model)
	}
	if restored.State != StateDiscovered {
		t.Fatalf("restored state = %s, want DISCOVERED (connection unproven)", restored.State)
	}
}

func TestStateTransitionGuard(t *testing.T) {
	cases := []struct {
		from, to State
		want     bool
	}{
		{StateDiscovered, StateConnected, false},
		{StateDiscovered, StateAuthenticating, true},
		{StateAuthRequired, StateAuthenticating, true},
		{StateAuthenticating, StateConnected, true},
		{StateConnected, StateVerified, true},
		{StateVerified, StateDegraded, true},
		{StateUnsupported, StateConnected, false},
		{StateAuthFailed, StateAuthRequired, true},
	}
	for _, tc := range cases {
		if got := CanTransition(tc.from, tc.to); got != tc.want {
			t.Errorf("CanTransition(%s, %s) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestRedactHidesSecretEverywhere(t *testing.T) {
	const secret = "sk-live-do-not-log-987654"
	cred := &Credential{ProfileID: "x", Values: map[string]string{FieldAPIKey: secret}}
	if got := Redact("provider said: "+secret, cred.SecretValues()...); strings.Contains(got, secret) {
		t.Fatalf("redaction failed: %q", got)
	}
	if fp := cred.Fingerprint(); fp == "" || strings.Contains(fp, secret) {
		t.Fatalf("fingerprint is not safe: %q", fp)
	}
}

func mustStat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return info
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
