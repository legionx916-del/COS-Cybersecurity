package aiconnect

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Acceptance: every legacy provider id is still in the catalogue.
func TestLegacyProviderIDsPreserved(t *testing.T) {
	// The twelve provider names that existed before the connection engine.
	legacy := map[string]string{
		"gemini":         ProtocolGemini,
		"cursor":         ProtocolUnsupported,
		"copilot":        ProtocolUnsupported,
		"kimi":           ProtocolUnsupported,
		"hermes":         ProtocolUnsupported,
		"claude-code":    ProtocolUnsupported,
		"codex":          ProtocolUnsupported,
		"opencode":       ProtocolUnsupported,
		"crewai-online":  ProtocolA2A,
		"swarm-online":   ProtocolA2A,
		"autogen-online": ProtocolA2A,
		"swarm-local":    ProtocolA2A,
	}

	have := map[string]Profile{}
	for _, profile := range DefaultProfiles() {
		have[profile.ID] = profile
	}
	for id, protocol := range legacy {
		profile, ok := have[id]
		if !ok {
			t.Fatalf("legacy profile %q disappeared from the catalogue", id)
		}
		if profile.Protocol != protocol {
			t.Fatalf("legacy profile %q protocol = %q, want %q", id, profile.Protocol, protocol)
		}
	}
	if len(have) <= len(legacy) {
		t.Fatalf("catalogue has %d profiles, expected the expansion set on top of %d legacy ids", len(have), len(legacy))
	}
}

// Acceptance: a protocol can be added without touching the engine core.
type echoAdapter struct{}

func (a *echoAdapter) Protocol() string { return "test-echo" }

func (a *echoAdapter) Prepare(_ context.Context, _ *Profile, c *Credential) (*Credential, error) {
	if c == nil {
		return &Credential{Values: map[string]string{}}, nil
	}
	return c.Clone(), nil
}

func (a *echoAdapter) Probe(context.Context, *Profile, *Credential) (*Discovery, error) {
	return &Discovery{Models: []string{"echo-1"}}, nil
}

func (a *echoAdapter) Verify(context.Context, *Profile, *Credential) (*Verification, error) {
	return &Verification{At: nowUTC(), Tested: []string{"echo"}, Sample: "ok"}, nil
}

func (a *echoAdapter) Execute(_ context.Context, _ *Profile, _ *Credential, req Request) (*Response, error) {
	return &Response{Text: "echo: " + req.Prompt, Model: "echo-1"}, nil
}

func (a *echoAdapter) Stream(context.Context, *Profile, *Credential, Request, func(Delta) error) error {
	return nil
}

func TestAdapterSDKRegistersNewProtocol(t *testing.T) {
	if err := RegisterAdapter("test-echo", func(*http.Client) Adapter { return &echoAdapter{} }); err != nil {
		t.Fatalf("RegisterAdapter: %v", err)
	}
	if err := RegisterAdapter("test-echo", func(*http.Client) Adapter { return &echoAdapter{} }); err == nil {
		t.Fatal("duplicate registration silently replaced an adapter")
	}
	if !contains(RegisteredProtocols(), "test-echo") {
		t.Fatalf("registered protocols = %v, want test-echo", RegisteredProtocols())
	}

	engine := newTestEngine(Profile{
		ID: "echo", Name: "Echo", Kind: KindSelfHosted, Protocol: "test-echo",
		Endpoint:    "http://echo.invalid",
		AuthMethods: []AuthMethod{AuthNone}, Capabilities: Capabilities{TextGeneration: true},
		State: StateDiscovered,
	})
	profile, err := engine.Connect(context.Background(), "echo")
	if err != nil {
		t.Fatalf("Connect with a registered adapter: %v", err)
	}
	if profile.State != StateConnected {
		t.Fatalf("state = %s, want CONNECTED", profile.State)
	}
	result, err := engine.Execute(context.Background(), "echo", Request{Prompt: "hi"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if result.Response.Text != "echo: hi" {
		t.Fatalf("text = %q", result.Response.Text)
	}
}

func TestBuiltInProtocolsRegistered(t *testing.T) {
	protocols := RegisteredProtocols()
	for _, want := range []string{ProtocolOpenAIChat, ProtocolAnthropic, ProtocolGemini, ProtocolOllama, ProtocolMCP, ProtocolA2A, ProtocolOAuthOpenAI, ProtocolAzureOpenAI, ProtocolBedrock} {
		if !contains(protocols, want) {
			t.Fatalf("protocol %q is not registered (have %v)", want, protocols)
		}
	}
}

// Azure: api-key header, deployment path and api-version query parameter.
func TestAzureOpenAIAdapterDeploymentContract(t *testing.T) {
	var gotPath, gotVersion, gotKey, gotDeployment string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotVersion = r.URL.Query().Get("api-version")
		gotKey = r.Header.Get("api-key")
		parts := strings.Split(r.URL.Path, "/")
		if len(parts) > 3 {
			gotDeployment = parts[3]
		}
		writeJSONBody(w, http.StatusOK, map[string]any{
			"model":   "gpt-4o",
			"choices": []map[string]any{{"message": map[string]any{"content": "ready"}}},
			"usage":   map[string]any{"prompt_tokens": 2, "completion_tokens": 1},
		})
	}))
	defer server.Close()

	engine := newTestEngine(Profile{
		ID: "azure", Name: "Azure", Kind: KindEnterprisePlatform, Protocol: ProtocolAzureOpenAI,
		Endpoint: server.URL, Model: "dep", APIVersion: "2024-10-21",
		AuthMethods: []AuthMethod{AuthAPIKey}, RequiresCredentials: true,
		Capabilities: Capabilities{TextGeneration: true}, State: StateDiscovered,
	})

	profile, err := engine.SetCredentials(context.Background(), "azure", map[string]string{FieldAPIKey: "azure-key-123"})
	if err != nil {
		t.Fatalf("SetCredentials: %v", err)
	}
	if profile.State != StateConnected {
		t.Fatalf("state = %s (%s), want CONNECTED", profile.State, profile.StateReason)
	}
	if gotKey != "azure-key-123" {
		t.Fatalf("api-key header = %q", gotKey)
	}
	if gotDeployment != "dep" {
		t.Fatalf("path = %q, want the deployment segment", gotPath)
	}
	if gotVersion != "2024-10-21" {
		t.Fatalf("api-version = %q", gotVersion)
	}
	if !strings.HasSuffix(gotPath, "/chat/completions") {
		t.Fatalf("path = %q", gotPath)
	}

	if _, err := engine.Verify(context.Background(), "azure"); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	result, err := engine.Execute(context.Background(), "azure", Request{Prompt: "hello"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if result.Response.Text != "ready" {
		t.Fatalf("text = %q", result.Response.Text)
	}
}

// Bedrock: SigV4 headers, model invoke path and Anthropic-on-Bedrock body.
func TestBedrockSignsInvokeModel(t *testing.T) {
	var auth, amzDate, payloadHash, body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		auth = r.Header.Get("Authorization")
		amzDate = r.Header.Get("X-Amz-Date")
		payloadHash = r.Header.Get("X-Amz-Content-Sha256")
		if !strings.HasPrefix(r.URL.Path, "/model/") || !strings.HasSuffix(r.URL.Path, "/invoke") {
			t.Errorf("unexpected invoke path %q", r.URL.Path)
		}
		writeJSONBody(w, http.StatusOK, map[string]any{
			"content": []map[string]any{{"type": "text", "text": "ready"}},
		})
	}))
	defer server.Close()

	engine := newTestEngine(Profile{
		ID: "bedrock", Name: "Bedrock", Kind: KindEnterprisePlatform, Protocol: ProtocolBedrock,
		Endpoint: server.URL, Region: "us-east-1", Model: "anthropic.claude-3-5-haiku-20241022-v1:0",
		AuthMethods: []AuthMethod{AuthAWSSigV4}, RequiresCredentials: true,
		Capabilities: Capabilities{TextGeneration: true}, State: StateDiscovered,
	})

	profile, err := engine.SetCredentials(context.Background(), "bedrock", map[string]string{
		FieldAccessKey: "AKIATESTKEY",
		FieldSecretKey: "secret-test-value",
	})
	if err != nil {
		t.Fatalf("SetCredentials: %v", err)
	}
	if profile.State != StateConnected {
		t.Fatalf("state = %s (%s), want CONNECTED", profile.State, profile.StateReason)
	}
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKIATESTKEY/") {
		t.Fatalf("Authorization = %q", auth)
	}
	if !strings.Contains(auth, "/us-east-1/bedrock/aws4_request") {
		t.Fatalf("credential scope missing region/service: %q", auth)
	}
	if !strings.Contains(auth, "SignedHeaders=content-type;host;x-amz-content-sha256;x-amz-date") {
		t.Fatalf("signed headers = %q", auth)
	}
	signature := auth[strings.LastIndex(auth, "Signature=")+len("Signature="):]
	if len(signature) != 64 || strings.Trim(signature, "0123456789abcdef") != "" {
		t.Fatalf("signature is not 64 hex characters: %q", signature)
	}
	if amzDate == "" || len(payloadHash) != 64 {
		t.Fatalf("amz date %q payload hash %q", amzDate, payloadHash)
	}
	if !strings.Contains(body, "bedrock-2023-05-31") || !strings.Contains(body, "max_tokens") {
		t.Fatalf("body is not an Anthropic-on-Bedrock payload: %s", body)
	}

	profileSnapshot := mustProfile(engine, "bedrock")
	text, err := AdapterFor(profileSnapshot).Execute(context.Background(), &profileSnapshot, mustCredential(t, engine, "bedrock"), Request{Prompt: "hi"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if text.Text != "ready" {
		t.Fatalf("text = %q", text.Text)
	}
}

func TestBedrockDeclaresUnsupportedFeatures(t *testing.T) {
	profile := Profile{ID: "bedrock", Protocol: ProtocolBedrock, Endpoint: "http://127.0.0.1:1", Region: "us-east-1", Model: "m"}
	adapter := &bedrockAdapter{wire: wire{client: http.DefaultClient}}
	if err := adapter.Stream(context.Background(), &profile, nil, Request{}, func(Delta) error { return nil }); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Stream: want ErrUnsupported, got %v", err)
	}
	credentials := &Credential{Values: map[string]string{FieldAccessKey: "a", FieldSecretKey: "b"}}
	if _, err := adapter.Execute(context.Background(), &profile, credentials, Request{
		Prompt: "hi", ResponseFormat: &ResponseFormat{Type: "json_schema", Schema: map[string]any{"type": "object"}},
	}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("structured output: want ErrUnsupported, got %v", err)
	}
}

// Discovery: only a service that actually answered is reported available, and
// adoption stops at DISCOVERED.
func TestDiscoveryProbesAndNeverClaimsConnection(t *testing.T) {
	server := fakeOllama(t)
	defer server.Close()

	engine := NewEngine(
		WithStore(NewMemStore()),
		WithProfiles([]Profile{{
			ID: "ollama", Name: "Ollama", Kind: KindLocalRuntime, Protocol: ProtocolOllama,
			AuthMethods: []AuthMethod{AuthNone}, Capabilities: Capabilities{TextGeneration: true},
			State: StateUnsupported,
		}}),
		WithDiscoveryCandidates([]DiscoveryCandidate{
			{ID: "ollama", Name: "Ollama", Protocol: ProtocolOllama, Endpoint: server.URL},
			{ID: "dead", Name: "Dead", Protocol: ProtocolOllama, Endpoint: "http://127.0.0.1:1"},
		}),
	)

	results := engine.Discover(context.Background())
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2", len(results))
	}
	if !results[0].Available || !results[0].Adopted {
		t.Fatalf("responding runtime = %+v, want available and adopted", results[0])
	}
	if len(results[0].Models) == 0 {
		t.Fatal("responding runtime reported no models")
	}
	if results[1].Available {
		t.Fatalf("closed port reported available: %+v", results[1])
	}
	if results[1].Detail == "" {
		t.Fatal("unavailable runtime gave no reason")
	}

	profile := mustProfile(engine, "ollama")
	if profile.Endpoint != server.URL {
		t.Fatalf("endpoint = %q, want the discovered endpoint", profile.Endpoint)
	}
	if profile.State != StateDiscovered {
		t.Fatalf("state = %s, want DISCOVERED (discovery is not a connection)", profile.State)
	}
}

// Fan-out: every agent is asked and every answer is reported.
func TestFanoutCollectsEveryAgent(t *testing.T) {
	const keyA = "sk-agent-a-123456"
	const keyB = "sk-agent-b-123456"
	serverA := fakeOpenAI(t, keyA, nil)
	defer serverA.Close()
	serverB := fakeOpenAI(t, keyB, nil)
	defer serverB.Close()

	profileA := openAIProfile(serverA.URL + "/v1")
	profileA.ID = "agent-a"
	profileB := openAIProfile(serverB.URL + "/v1")
	profileB.ID = "agent-b"

	engine := newTestEngine(profileA, profileB)
	if _, err := engine.SetCredentials(context.Background(), "agent-a", map[string]string{FieldAPIKey: keyA}); err != nil {
		t.Fatalf("agent-a credentials: %v", err)
	}
	if _, err := engine.SetCredentials(context.Background(), "agent-b", map[string]string{FieldAPIKey: keyB}); err != nil {
		t.Fatalf("agent-b credentials: %v", err)
	}

	result, err := engine.Orchestrate(context.Background(), OrchestrationRequest{
		Request:  Request{Prompt: "hello"},
		Strategy: StrategyFanout,
	})
	if err != nil {
		t.Fatalf("Orchestrate fanout: %v", err)
	}
	if len(result.Outputs) != 2 {
		t.Fatalf("outputs = %d, want 2", len(result.Outputs))
	}
	for _, output := range result.Outputs {
		if output.Error != "" {
			t.Fatalf("agent %s failed: %s", output.ProfileID, output.Error)
		}
		if output.Text == "" {
			t.Fatalf("agent %s returned no text", output.ProfileID)
		}
	}
	if result.Answer == "" || result.ProfileID == "" {
		t.Fatalf("fanout answer = %+v", result)
	}

	chained, err := engine.Orchestrate(context.Background(), OrchestrationRequest{Request: Request{Prompt: "hello"}, Strategy: StrategyChain})
	if err != nil {
		t.Fatalf("Orchestrate chain: %v", err)
	}
	if len(chained.Outputs) != 1 || chained.Answer == "" {
		t.Fatalf("chain result = %+v", chained)
	}
	if _, err := engine.Orchestrate(context.Background(), OrchestrationRequest{Request: Request{Prompt: "x"}, Strategy: "nonsense"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("unknown strategy: want ErrInvalidRequest, got %v", err)
	}
}

// Diagnostics: read-only, reasons are specific and state does not change.
func TestDiagnosticsExplainFailureWithoutChangingState(t *testing.T) {
	engine := newTestEngine(Profile{
		ID: "down", Name: "Down", Kind: KindAPIProvider, Protocol: ProtocolOpenAIChat,
		Endpoint: "http://127.0.0.1:1/v1", Model: "m",
		AuthMethods: []AuthMethod{AuthNone}, Capabilities: Capabilities{TextGeneration: true},
		State: StateDiscovered,
	})

	report, err := engine.Diagnose(context.Background(), "down")
	if err != nil {
		t.Fatalf("Diagnose: %v", err)
	}
	statuses := map[string]string{}
	for _, check := range report.Checks {
		statuses[check.Name] = check.Status
	}
	if statuses["tcp"] != "fail" {
		t.Fatalf("tcp check = %q, want fail (checks: %+v)", statuses["tcp"], report.Checks)
	}
	if statuses["adapter"] != "pass" {
		t.Fatalf("adapter check = %q", statuses["adapter"])
	}
	if report.Recovery == "" {
		t.Fatal("diagnostics gave no recovery hint")
	}
	if profile := mustProfile(engine, "down"); profile.State != StateDiscovered {
		t.Fatalf("diagnostics changed the state to %s", profile.State)
	}
}

// Structured output and images are sent as documented, not faked.
func TestOpenAIStructuredOutputAndImages(t *testing.T) {
	var captured map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&captured)
		writeJSONBody(w, http.StatusOK, map[string]any{
			"model":   "test-model",
			"choices": []map[string]any{{"message": map[string]any{"content": `{"ok":true}`}}},
		})
	}))
	defer server.Close()

	adapter := &openAIAdapter{wire: wire{client: server.Client()}}
	profile := openAIProfile(server.URL)
	resp, err := adapter.Execute(context.Background(), &profile, &Credential{Values: map[string]string{FieldAPIKey: "k"}}, Request{
		Prompt:         "describe",
		ResponseFormat: &ResponseFormat{Type: "json_schema", Name: "out", Strict: true, Schema: map[string]any{"type": "object"}},
		Images:         []Image{{Data: "aGk=", MediaType: "image/png"}},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Text != `{"ok":true}` {
		t.Fatalf("text = %q", resp.Text)
	}

	format, _ := captured["response_format"].(map[string]any)
	if format["type"] != "json_schema" {
		t.Fatalf("response_format = %+v", captured["response_format"])
	}
	if schema, _ := format["json_schema"].(map[string]any); schema["name"] != "out" || schema["strict"] != true {
		t.Fatalf("json_schema = %+v", format["json_schema"])
	}

	messages, _ := captured["messages"].([]any)
	last, _ := messages[len(messages)-1].(map[string]any)
	parts, ok := last["content"].([]any)
	if !ok || len(parts) != 2 {
		t.Fatalf("content parts = %+v", last["content"])
	}
	imagePart, _ := parts[1].(map[string]any)
	imageURL, _ := imagePart["image_url"].(map[string]any)
	if imageURL["url"] != "data:image/png;base64,aGk=" {
		t.Fatalf("image url = %v", imageURL["url"])
	}
}

func TestAnthropicRefusesStructuredOutput(t *testing.T) {
	adapter := &anthropicAdapter{wire: wire{client: http.DefaultClient}}
	profile := Profile{Protocol: ProtocolAnthropic, Endpoint: "http://127.0.0.1:1", Model: "claude"}
	_, err := adapter.Execute(context.Background(), &profile, &Credential{Values: map[string]string{FieldAPIKey: "k"}}, Request{
		Prompt: "hi", ResponseFormat: &ResponseFormat{Type: "json_schema", Schema: map[string]any{"type": "object"}},
	})
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("want ErrUnsupported, got %v", err)
	}
}

// ---------------------------------------------------------------- helpers

func mustProfile(e *Engine, id string) Profile {
	profile, err := e.Get(id)
	if err != nil {
		panic(err)
	}
	return profile
}

func mustCredential(t *testing.T, e *Engine, id string) *Credential {
	t.Helper()
	ent, err := e.lookup(id)
	if err != nil {
		t.Fatalf("lookup %s: %v", id, err)
	}
	cred, ok := e.credentialFor(ent)
	if !ok {
		t.Fatalf("no credential stored for %s", id)
	}
	return cred
}
