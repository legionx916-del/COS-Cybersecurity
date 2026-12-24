package toolfabric

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testToken = "super-secret-token-value"

type fakeGitHub struct {
	server   *httptest.Server
	reads    atomic.Int32
	writes   atomic.Int32
	fail     atomic.Bool
	slow     time.Duration
	authSeen atomic.Value
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	t.Helper()
	fake := &fakeGitHub{}
	mux := http.NewServeMux()
	record := func(r *http.Request) {
		fake.authSeen.Store(r.Header.Get("Authorization"))
	}
	mux.HandleFunc("/repos/acme/demo", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		fake.reads.Add(1)
		if fake.fail.Load() {
			http.Error(w, "boom", http.StatusBadGateway)
			return
		}
		if fake.slow > 0 {
			time.Sleep(fake.slow)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"full_name": "acme/demo", "stargazers_count": 42, "private": false})
	})
	mux.HandleFunc("/repos/acme/demo/issues", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		if r.Method == http.MethodPost {
			fake.writes.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 7})
			return
		}
		fake.reads.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{map[string]any{"number": 1}}})
	})
	mux.HandleFunc("/rate_limit", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"resources": map[string]any{}})
	})
	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)
	return fake
}

func testService(t *testing.T, opts Options) (*Service, *Registry) {
	t.Helper()
	opts.AllowPrivateHosts = true
	if opts.Now == nil {
		opts.Now = time.Now
	}
	registry, err := NewRegistry(t.TempDir(), []byte("0123456789abcdef0123456789abcdef"), opts)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	service, err := registry.Service("wsp_tools")
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	return service, registry
}

func connectGitHub(t *testing.T, service *Service, baseURL string, auth string, scopes ...string) Connector {
	t.Helper()
	connector, err := service.Connect(Connector{
		ID:         "github",
		Name:       "GitHub",
		Kind:       KindGitHub,
		BaseURL:    baseURL,
		AuthType:   auth,
		Scopes:     scopes,
		AuthHeader: "Authorization",
	}, "owner@example.com")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	return connector
}

func TestReadExecutesImmediatelyAndIsIdempotent(t *testing.T) {
	fake := newFakeGitHub(t)
	service, _ := testService(t, Options{})
	connectGitHub(t, service, fake.server.URL, AuthNone, ScopeRead)

	action, receipt, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "read-1", "owner@example.com")
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if receipt.Outcome != OutcomeOK || receipt.HTTPStatus != 200 {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.Status != ExecSucceeded {
		t.Fatalf("execution status = %q, want %s", receipt.Status, ExecSucceeded)
	}
	if verified, reason := service.VerifyReceipt(receipt); !verified {
		t.Fatalf("receipt did not verify: %s", reason)
	}
	if receipt.ApprovedBy != "" {
		t.Fatalf("read receipt should not claim an approver: %q", receipt.ApprovedBy)
	}
	if action.Status != StatusExecuted || action.ReceiptID != receipt.ID {
		t.Fatalf("action = %+v", action)
	}
	if len(receipt.Evidence) == 0 || !strings.Contains(strings.Join(receipt.Evidence, " "), "acme/demo") {
		t.Fatalf("evidence = %v", receipt.Evidence)
	}
	if fake.reads.Load() != 1 {
		t.Fatalf("reads = %d, want 1", fake.reads.Load())
	}

	again, againReceipt, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "read-1", "owner@example.com")
	if err != nil {
		t.Fatalf("idempotent execute: %v", err)
	}
	if again.ID != action.ID || againReceipt.ID != receipt.ID {
		t.Fatalf("idempotency returned a new action: %s vs %s", again.ID, action.ID)
	}
	if fake.reads.Load() != 1 {
		t.Fatalf("duplicate read reached the provider: %d", fake.reads.Load())
	}
}

func TestSensitiveActionNeedsApprovalAndRunsOnce(t *testing.T) {
	fake := newFakeGitHub(t)
	service, _ := testService(t, Options{})
	connectGitHub(t, service, fake.server.URL, AuthBearer, ScopeRead, ScopeWrite)
	if _, err := service.SetCredential("github", testToken, "owner@example.com"); err != nil {
		t.Fatalf("credential: %v", err)
	}

	action, _, err := service.Execute(context.Background(), "github", "issue.create",
		map[string]string{"owner": "acme", "repo": "demo", "title": "Hello", "body": "World"}, "write-1", "analyst@example.com")
	if !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("execute without approval = %v, want ErrApprovalRequired", err)
	}
	if action.Status != StatusPending {
		t.Fatalf("status = %s, want pending", action.Status)
	}
	if action.ExecutionStatus != ExecPending {
		t.Fatalf("execution status = %q, want %s", action.ExecutionStatus, ExecPending)
	}
	if action.Digest == "" {
		t.Fatal("pending action has no digest")
	}
	if fake.writes.Load() != 0 {
		t.Fatal("a sensitive action reached the provider before approval")
	}

	approved, err := service.Approve(action.ID, "owner@example.com")
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if approved.Status != StatusApproved || approved.ApprovedBy != "owner@example.com" {
		t.Fatalf("approved = %+v", approved)
	}

	executed, receipt, err := service.ExecuteApproved(context.Background(), action.ID, "owner@example.com")
	if err != nil {
		t.Fatalf("execute approved: %v", err)
	}
	if executed.Status != StatusExecuted || receipt.Outcome != OutcomeOK {
		t.Fatalf("executed = %+v receipt = %+v", executed, receipt)
	}
	if executed.ExecutionStatus != ExecSucceeded || receipt.Status != ExecSucceeded {
		t.Fatalf("execution status = %q / %q, want %s", executed.ExecutionStatus, receipt.Status, ExecSucceeded)
	}
	if !strings.Contains(strings.Join(receipt.Evidence, " "), "issue #7") {
		t.Fatalf("evidence = %v", receipt.Evidence)
	}
	if fake.writes.Load() != 1 {
		t.Fatalf("writes = %d, want 1", fake.writes.Load())
	}

	if _, _, err := service.ExecuteApproved(context.Background(), action.ID, "owner@example.com"); err != nil {
		t.Fatalf("second execute: %v", err)
	}
	if fake.writes.Load() != 1 {
		t.Fatalf("approved action executed twice: %d", fake.writes.Load())
	}
}

func TestRevokedCredentialStopsImmediately(t *testing.T) {
	fake := newFakeGitHub(t)
	service, _ := testService(t, Options{})
	connectGitHub(t, service, fake.server.URL, AuthBearer, ScopeRead)
	if _, _, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "", "owner@example.com"); !errors.Is(err, ErrCredentialMissing) {
		t.Fatalf("read without credentials = %v", err)
	}
	if _, err := service.SetCredential("github", testToken, "owner@example.com"); err != nil {
		t.Fatalf("credential: %v", err)
	}
	if _, _, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "with-creds", "owner@example.com"); err != nil {
		t.Fatalf("read with credentials: %v", err)
	}
	if seen, _ := fake.authSeen.Load().(string); seen != "Bearer "+testToken {
		t.Fatalf("auth header = %q", seen)
	}
	if _, err := service.RevokeCredential("github", "owner@example.com"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, _, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "after-revoke", "owner@example.com"); !errors.Is(err, ErrCredentialMissing) {
		t.Fatalf("read after revoke = %v", err)
	}
	if fake.reads.Load() != 1 {
		t.Fatalf("revoked credential still reached the provider: %d reads", fake.reads.Load())
	}
}

func TestRateLimitAndCircuitBreaker(t *testing.T) {
	fake := newFakeGitHub(t)
	service, _ := testService(t, Options{ReadLimit: 1, Window: time.Minute, CircuitThreshold: 1, CircuitCooldown: time.Minute})
	connectGitHub(t, service, fake.server.URL, AuthNone, ScopeRead)

	if _, _, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "", "owner@example.com"); err != nil {
		t.Fatalf("first read: %v", err)
	}
	if _, _, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "", "owner@example.com"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("second read = %v, want rate limited", err)
	}

	// A failing connector opens its breaker after the configured threshold.
	fake.fail.Store(true)
	service2, _ := testService(t, Options{ReadLimit: 10, CircuitThreshold: 1, CircuitCooldown: time.Minute})
	connectGitHub(t, service2, fake.server.URL, AuthNone, ScopeRead)
	if _, _, err := service2.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "", "owner@example.com"); err == nil {
		t.Fatal("expected the failing read to error")
	}
	if _, _, err := service2.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "", "owner@example.com"); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("second failing read = %v, want circuit open", err)
	}
}

func TestTimeoutIsRecordedAsAFailure(t *testing.T) {
	fake := newFakeGitHub(t)
	fake.slow = 300 * time.Millisecond
	service, _ := testService(t, Options{Timeout: 60 * time.Millisecond, ReadLimit: 10})
	connectGitHub(t, service, fake.server.URL, AuthNone, ScopeRead)

	_, receipt, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "", "owner@example.com")
	if err == nil {
		t.Fatal("expected a timeout")
	}
	if receipt.Outcome != OutcomeError || !strings.Contains(receipt.Error, "timed out") {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.Status != ExecUnknown {
		t.Fatalf("timeout status = %q, want %s", receipt.Status, ExecUnknown)
	}
	receipts, _ := service.Receipts()
	if len(receipts) != 1 || receipts[0].Outcome != OutcomeError {
		t.Fatalf("receipt log = %+v", receipts)
	}
}

func TestScopeMustBeDeclared(t *testing.T) {
	fake := newFakeGitHub(t)
	service, _ := testService(t, Options{})
	connectGitHub(t, service, fake.server.URL, AuthNone, ScopeRead)
	if _, _, err := service.Execute(context.Background(), "github", "issue.create",
		map[string]string{"owner": "acme", "repo": "demo", "title": "x"}, "", "owner@example.com"); !errors.Is(err, ErrScopeMissing) {
		t.Fatalf("write on a read-only connector = %v, want scope missing", err)
	}
}

func TestSecretsStayOutOfAPIViewsAndFiles(t *testing.T) {
	fake := newFakeGitHub(t)
	service, registry := testService(t, Options{})
	connectGitHub(t, service, fake.server.URL, AuthBearer, ScopeRead)
	if _, err := service.SetCredential("github", testToken, "owner@example.com"); err != nil {
		t.Fatalf("credential: %v", err)
	}
	connectors, err := service.Connectors()
	if err != nil {
		t.Fatalf("connectors: %v", err)
	}
	raw, _ := json.Marshal(connectors)
	if strings.Contains(string(raw), testToken) {
		t.Fatal("connector list leaked the secret")
	}
	if !connectors[0].HasCredential {
		t.Fatal("has_credential should be true without revealing the value")
	}
	receipts, _ := service.Receipts()
	rawReceipts, _ := json.Marshal(receipts)
	if strings.Contains(string(rawReceipts), testToken) {
		t.Fatal("receipts leaked the secret")
	}
	path := ""
	if snapshot, err := registry.Store("wsp_tools"); err == nil {
		_ = snapshot
		path = registry.dir + "/wsp_tools.toolfabric.enc.json"
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	if strings.Contains(string(onDisk), testToken) || strings.Contains(string(onDisk), "acme/demo") {
		t.Fatal("encrypted store leaked plaintext")
	}
}

func TestWorkspacesAreIsolated(t *testing.T) {
	fake := newFakeGitHub(t)
	service, registry := testService(t, Options{})
	connectGitHub(t, service, fake.server.URL, AuthNone, ScopeRead)
	other, err := registry.Service("wsp_other")
	if err != nil {
		t.Fatalf("other service: %v", err)
	}
	connectors, err := other.Connectors()
	if err != nil {
		t.Fatalf("other connectors: %v", err)
	}
	if len(connectors) != 0 {
		t.Fatalf("workspace leaked connectors: %+v", connectors)
	}
	if _, _, err := other.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "", "owner@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other workspace execute = %v", err)
	}
}

func TestConnectorValidationRejectsUnsafeTargets(t *testing.T) {
	registry, err := NewRegistry(t.TempDir(), []byte("0123456789abcdef0123456789abcdef"), Options{})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	service, err := registry.Service("wsp_tools")
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	cases := []Connector{
		{ID: "bad id", Kind: KindGitHub, Scopes: []string{ScopeRead}},
		{ID: "bad-scope", Kind: KindGitHub, Scopes: []string{"root"}},
		{ID: "bad-kind", Kind: "ftp", Scopes: []string{ScopeRead}},
		{ID: "http", Kind: KindHTTP, BaseURL: "http://example.com", Scopes: []string{ScopeRead}},
		{ID: "private", Kind: KindHTTP, BaseURL: "https://127.0.0.1", Scopes: []string{ScopeRead}},
		{ID: "local", Kind: KindHTTP, BaseURL: "https://localhost", Scopes: []string{ScopeRead}},
	}
	for _, connector := range cases {
		if _, err := service.Connect(connector, "owner@example.com"); err == nil {
			t.Fatalf("connector %q was accepted", connector.ID)
		}
	}
}

func TestApprovalExpiry(t *testing.T) {
	fake := newFakeGitHub(t)
	clock := time.Now()
	now := func() time.Time { return clock }
	service, _ := testService(t, Options{Now: now, ApprovalTTL: time.Second})
	connectGitHub(t, service, fake.server.URL, AuthBearer, ScopeWrite)
	if _, err := service.SetCredential("github", testToken, "owner@example.com"); err != nil {
		t.Fatalf("credential: %v", err)
	}
	action, _, err := service.Execute(context.Background(), "github", "issue.create",
		map[string]string{"owner": "acme", "repo": "demo", "title": "Expired"}, "", "analyst@example.com")
	if !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("prepare = %v", err)
	}
	if _, err := service.Approve(action.ID, "owner@example.com"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	clock = clock.Add(2 * time.Second)
	if _, _, err := service.ExecuteApproved(context.Background(), action.ID, "owner@example.com"); !errors.Is(err, ErrApprovalExpired) {
		t.Fatalf("expired approval = %v", err)
	}
	if fake.writes.Load() != 0 {
		t.Fatal("expired approval executed")
	}
}

func TestReceiptIsWrittenForBlockedCalls(t *testing.T) {
	fake := newFakeGitHub(t)
	service, _ := testService(t, Options{ReadLimit: 0})
	// ReadLimit 0 falls back to the default, so force the breaker open instead.
	fake.fail.Store(true)
	service2, _ := testService(t, Options{CircuitThreshold: 1, CircuitCooldown: time.Minute})
	connectGitHub(t, service2, fake.server.URL, AuthNone, ScopeRead)
	_, _, _ = service2.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "", "owner@example.com")
	_, receipt, err := service2.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "", "owner@example.com")
	if !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("blocked call = %v", err)
	}
	if receipt.Outcome != OutcomeBlocked || receipt.Error == "" {
		t.Fatalf("blocked receipt = %+v", receipt)
	}
	_ = service
}

func TestNegotiationLimitsOperationsToDeclaredScopes(t *testing.T) {
	fake := newFakeGitHub(t)
	service, _ := testService(t, Options{})
	connectGitHub(t, service, fake.server.URL, AuthBearer, ScopeRead)

	connector, negotiation, err := service.Negotiate("github")
	if err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if negotiation.Activated {
		t.Fatal("a connector without a credential activated itself")
	}
	if len(negotiation.Blockers) == 0 {
		t.Fatal("missing credential was not reported as a blocker")
	}
	if !containsString(negotiation.Capabilities, "repo.get") {
		t.Fatalf("capabilities = %v, want repo.get", negotiation.Capabilities)
	}
	if containsString(negotiation.Capabilities, "issue.create") {
		t.Fatalf("read-only connector negotiated a write: %v", negotiation.Capabilities)
	}
	if len(negotiation.Unsupported) == 0 {
		t.Fatal("unsupported actions were not reported")
	}
	if len(connector.Capabilities) != len(negotiation.Capabilities) || connector.NegotiatedAt == nil {
		t.Fatalf("connector did not record the negotiation: %+v", connector)
	}

	// Once a user-supplied credential exists the same negotiation activates it,
	// still without a provider call.
	if _, err := service.SetCredential("github", testToken, "owner@example.com"); err != nil {
		t.Fatalf("credential: %v", err)
	}
	preview, err := service.Prepare("github", "repo.get", map[string]string{"owner": "acme", "repo": "demo"})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if !preview.Activated || !preview.Ready {
		t.Fatalf("preview = %+v, want an activated, ready read", preview)
	}
	if fake.reads.Load() != 0 || fake.writes.Load() != 0 {
		t.Fatal("negotiation or preparation contacted the provider")
	}
}

func TestPrepareDescribesTheRequestWithoutRunningIt(t *testing.T) {
	fake := newFakeGitHub(t)
	service, _ := testService(t, Options{})
	connectGitHub(t, service, fake.server.URL, AuthNone, ScopeRead)

	preview, err := service.Prepare("github", "repo.get", map[string]string{"owner": "acme", "repo": "demo"})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if !preview.Ready || preview.RequiresApproval {
		t.Fatalf("preview = %+v", preview)
	}
	if preview.Method != http.MethodGet || !strings.Contains(preview.Endpoint, "/repos/acme/demo") {
		t.Fatalf("request = %s %s", preview.Method, preview.Endpoint)
	}
	if preview.Digest == "" || preview.Class != ClassRead || preview.Scope != ScopeRead {
		t.Fatalf("preview = %+v", preview)
	}
	if fake.reads.Load() != 0 {
		t.Fatal("prepare reached the provider")
	}
	if actions, _ := service.Actions(); len(actions) != 0 {
		t.Fatalf("prepare recorded an action: %+v", actions)
	}
	if receipts, _ := service.Receipts(); len(receipts) != 0 {
		t.Fatalf("prepare recorded a receipt: %+v", receipts)
	}

	// A write preview says approval is required and never invents a capability.
	if _, _, err := service.Execute(context.Background(), "github", "issue.create",
		map[string]string{"owner": "acme", "repo": "demo", "title": "Dry run"}, "", "owner@example.com"); !errors.Is(err, ErrScopeMissing) {
		t.Fatalf("write on a read-only connector = %v", err)
	}
	writePreview, err := service.Prepare("github", "issue.create", map[string]string{"owner": "acme", "repo": "demo", "title": "Dry run"})
	if err != nil {
		t.Fatalf("prepare write: %v", err)
	}
	if writePreview.Ready || writePreview.ScopeDeclared || len(writePreview.Blockers) == 0 {
		t.Fatalf("write preview should be blocked: %+v", writePreview)
	}
}

func TestPrepareRedactsSensitiveParameters(t *testing.T) {
	service, _ := testService(t, Options{})
	if _, err := service.Connect(Connector{
		ID: "http", Name: "HTTP", Kind: KindHTTP, BaseURL: "https://example.com",
		AuthType: AuthNone, Scopes: []string{ScopeRead},
	}, "owner@example.com"); err != nil {
		t.Fatalf("connect: %v", err)
	}
	preview, err := service.Prepare("http", "http.get", map[string]string{"path": "/get", "api_token": "should-not-appear"})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if preview.Params["api_token"] != "[redacted]" {
		t.Fatalf("params = %v", preview.Params)
	}
	if !containsString(preview.Redacted, "api_token") {
		t.Fatalf("redacted = %v", preview.Redacted)
	}
	if strings.Contains(preview.Digest, "should-not-appear") {
		t.Fatal("the digest leaked a parameter value")
	}
}

func TestReceiptsAreSignedAndTamperEvident(t *testing.T) {
	fake := newFakeGitHub(t)
	service, _ := testService(t, Options{})
	connectGitHub(t, service, fake.server.URL, AuthNone, ScopeRead)
	_, receipt, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "sign-1", "owner@example.com")
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if receipt.Signature == "" || receipt.SignatureAlgorithm != "HMAC-SHA256" || receipt.SignerKeyID == "" {
		t.Fatalf("receipt is not signed: %+v", receipt)
	}
	stored, verified, reason, err := service.VerifyReceiptByID(receipt.ID)
	if err != nil || !verified {
		t.Fatalf("stored receipt did not verify: %v %s", err, reason)
	}
	if stored.ID != receipt.ID {
		t.Fatalf("verified receipt = %+v", stored)
	}

	forged := receipt
	forged.HTTPStatus = 500
	if verified, _ := service.VerifyReceipt(forged); verified {
		t.Fatal("a changed HTTP status still verified")
	}
	forged = receipt
	forged.Evidence = append(append([]string(nil), receipt.Evidence...), "forged evidence")
	if verified, _ := service.VerifyReceipt(forged); verified {
		t.Fatal("added evidence still verified")
	}
	forged = receipt
	forged.Signature = ""
	if verified, _ := service.VerifyReceipt(forged); verified {
		t.Fatal("an unsigned receipt verified")
	}
}

func TestProviderFailureIsAFailedReceipt(t *testing.T) {
	fake := newFakeGitHub(t)
	fake.fail.Store(true)
	service, _ := testService(t, Options{})
	connectGitHub(t, service, fake.server.URL, AuthNone, ScopeRead)
	_, receipt, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "fail-1", "owner@example.com")
	if err == nil {
		t.Fatal("expected the provider failure to be reported")
	}
	if receipt.Status != ExecFailed || receipt.HTTPStatus != http.StatusBadGateway {
		t.Fatalf("receipt = %+v, want FAILED with the provider status", receipt)
	}
	if receipt.Error == "" {
		t.Fatal("failed receipt has no provider error")
	}
}

func TestRateLimitedReceiptIsRejected(t *testing.T) {
	fake := newFakeGitHub(t)
	service, _ := testService(t, Options{ReadLimit: 1, Window: time.Minute})
	connectGitHub(t, service, fake.server.URL, AuthNone, ScopeRead)
	if _, _, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "", "owner@example.com"); err != nil {
		t.Fatalf("first read: %v", err)
	}
	_, receipt, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "", "owner@example.com")
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("second read = %v", err)
	}
	if receipt.Status != ExecRejected || receipt.Outcome != OutcomeBlocked {
		t.Fatalf("rate-limited receipt = %+v", receipt)
	}
	if verified, reason := service.VerifyReceipt(receipt); !verified {
		t.Fatalf("rejection receipt did not verify: %s", reason)
	}
}

func TestIdempotencyKeyIsBoundToTheOperation(t *testing.T) {
	fake := newFakeGitHub(t)
	service, _ := testService(t, Options{})
	connectGitHub(t, service, fake.server.URL, AuthNone, ScopeRead)

	if _, _, err := service.Execute(context.Background(), "github", "repo.get",
		map[string]string{"owner": "acme", "repo": "demo"}, "shared-key", "owner@example.com"); err != nil {
		t.Fatalf("first read: %v", err)
	}
	_, _, err := service.Execute(context.Background(), "github", "issues.list",
		map[string]string{"owner": "acme", "repo": "demo"}, "shared-key", "owner@example.com")
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("reused key for another action = %v, want ErrInvalidRequest", err)
	}
	if fake.reads.Load() != 1 {
		t.Fatalf("the second action reached the provider: %d reads", fake.reads.Load())
	}
	if actions, _ := service.Actions(); len(actions) != 1 {
		t.Fatalf("a rejected replay recorded an action: %+v", actions)
	}
}

func TestReplayingAPendingActionKeepsAskingForApproval(t *testing.T) {
	fake := newFakeGitHub(t)
	service, _ := testService(t, Options{})
	connectGitHub(t, service, fake.server.URL, AuthBearer, ScopeRead, ScopeWrite)
	if _, err := service.SetCredential("github", testToken, "owner@example.com"); err != nil {
		t.Fatalf("credential: %v", err)
	}
	params := map[string]string{"owner": "acme", "repo": "demo", "title": "Pending replay"}
	first, _, err := service.Execute(context.Background(), "github", "issue.create", params, "pending-key", "analyst@example.com")
	if !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("first request = %v", err)
	}
	again, receipt, err := service.Execute(context.Background(), "github", "issue.create", params, "pending-key", "analyst@example.com")
	if !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("replay = %v, want ErrApprovalRequired", err)
	}
	if again.ID != first.ID {
		t.Fatalf("replay created a new action: %s vs %s", again.ID, first.ID)
	}
	if receipt.ID != "" {
		t.Fatalf("pending replay claimed a receipt: %+v", receipt)
	}
	if actions, _ := service.Actions(); len(actions) != 1 {
		t.Fatalf("replay recorded %d actions", len(actions))
	}
	if fake.writes.Load() != 0 {
		t.Fatal("a pending replay reached the provider")
	}
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func ExampleService() {
	fmt.Println("tool fabric: reads execute, sensitive actions require approval")
	// Output: tool fabric: reads execute, sensitive actions require approval
}
