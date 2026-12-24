package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const connectorSecret = "ghp_api_test_secret_value"

func newFakeProvider(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	writes := &atomic.Int32{}
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/demo", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"full_name": "acme/demo", "stargazers_count": 12, "private": false})
	})
	mux.HandleFunc("/repos/acme/demo/issues", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			writes.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 3})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
	})
	mux.HandleFunc("/rate_limit", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server, writes
}

func TestToolFabricReadApprovalAndIsolation(t *testing.T) {
	provider, writes := newFakeProvider(t)
	h := newAPIHarness(t)
	owner := bootstrapOwner(t, h)
	workspaceID := createWorkspace(t, h, owner, "Fabric Alpha")
	analyst := joinWorkspace(t, h, owner, workspaceID, "fabric-analyst@example.com", "fabric analyst password", "analyst")

	// Only an admin may create a connector.
	status, _ := h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/integrations", analyst,
		`{"id":"github","name":"GitHub","kind":"github","scopes":["read"]}`)
	if status != http.StatusForbidden {
		t.Fatalf("analyst connector create: status %d, want 403", status)
	}

	status, body := h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/integrations", owner,
		`{"id":"github","name":"GitHub test","kind":"github","base_url":"`+provider.URL+`","auth_type":"bearer","scopes":["read","write"]}`)
	if status != http.StatusCreated {
		t.Fatalf("create connector: status %d body %v", status, body)
	}
	connector, _ := body["connector"].(map[string]any)
	if has, _ := connector["has_credential"].(bool); has {
		t.Fatal("connector claims a credential before one is set")
	}

	status, body = h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/integrations/github/credentials", owner,
		`{"secret":"`+connectorSecret+`"}`)
	if status != http.StatusOK {
		t.Fatalf("set credential: status %d body %v", status, body)
	}
	if strings.Contains(toJSON(t, body), connectorSecret) {
		t.Fatal("credential response leaked the secret")
	}

	status, listing := h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/integrations", analyst, "")
	if status != http.StatusOK {
		t.Fatalf("list integrations: status %d", status)
	}
	if strings.Contains(toJSON(t, listing), connectorSecret) {
		t.Fatal("connector listing leaked the secret")
	}
	connectors, _ := listing["connectors"].([]any)
	if len(connectors) != 1 {
		t.Fatalf("connectors = %v", listing["connectors"])
	}
	if has, _ := connectors[0].(map[string]any)["has_credential"].(bool); !has {
		t.Fatal("has_credential should be true")
	}

	// A read executes immediately and records a receipt.
	status, body = h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/integrations/actions", analyst,
		`{"connector_id":"github","action":"repo.get","params":{"owner":"acme","repo":"demo"},"idempotency_key":"read-1"}`)
	if status != http.StatusOK {
		t.Fatalf("read action: status %d body %v", status, body)
	}
	receipt, _ := body["receipt"].(map[string]any)
	if outcome, _ := receipt["outcome"].(string); outcome != "ok" {
		t.Fatalf("read receipt = %v", receipt)
	}
	if strings.Contains(toJSON(t, receipt), connectorSecret) {
		t.Fatal("receipt leaked the secret")
	}

	// A sensitive action is recorded, but nothing reaches the provider.
	status, body = h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/integrations/actions", analyst,
		`{"connector_id":"github","action":"issue.create","params":{"owner":"acme","repo":"demo","title":"Approval test"},"idempotency_key":"write-1"}`)
	if status != http.StatusAccepted {
		t.Fatalf("sensitive prepare: status %d body %v", status, body)
	}
	action, _ := body["action"].(map[string]any)
	actionID, _ := action["id"].(string)
	if status, _ := action["status"].(string); status != "pending_approval" {
		t.Fatalf("action status = %q", status)
	}
	if writes.Load() != 0 {
		t.Fatal("sensitive action reached the provider before approval")
	}

	// The requester (analyst) has no send permission and cannot approve.
	if status, _ := h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/integrations/actions/"+actionID+"/approve", analyst, ""); status != http.StatusForbidden {
		t.Fatalf("analyst approve: status %d, want 403", status)
	}
	if status, body := h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/integrations/actions/"+actionID+"/approve", owner, ""); status != http.StatusOK {
		t.Fatalf("owner approve: status %d body %v", status, body)
	}
	if status, _ := h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/integrations/actions/"+actionID+"/execute", analyst, ""); status != http.StatusForbidden {
		t.Fatalf("analyst execute: status %d, want 403", status)
	}
	status, body = h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/integrations/actions/"+actionID+"/execute", owner, "")
	if status != http.StatusOK {
		t.Fatalf("owner execute: status %d body %v", status, body)
	}
	if writes.Load() != 1 {
		t.Fatalf("provider writes = %d, want 1", writes.Load())
	}
	executed, _ := body["action"].(map[string]any)
	if state, _ := executed["status"].(string); state != "executed" {
		t.Fatalf("executed status = %q", state)
	}

	// Repeating the same idempotency key does not run the action again.
	if status, _ := h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/integrations/actions", owner,
		`{"connector_id":"github","action":"issue.create","params":{"owner":"acme","repo":"demo","title":"Approval test"},"idempotency_key":"write-1"}`); status != http.StatusAccepted && status != http.StatusOK {
		t.Fatalf("duplicate prepare: status %d", status)
	}
	if writes.Load() != 1 {
		t.Fatalf("duplicate idempotency executed again: %d", writes.Load())
	}

	// Revocation is immediate.
	if status, _ := h.do(t, http.MethodDelete, "/v1/workspaces/"+workspaceID+"/integrations/github/credentials", owner, ""); status != http.StatusOK {
		t.Fatalf("revoke: status %d", status)
	}
	status, body = h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/integrations/actions", analyst,
		`{"connector_id":"github","action":"repo.get","params":{"owner":"acme","repo":"demo"}}`)
	if status != http.StatusConflict {
		t.Fatalf("read after revocation: status %d body %v, want 409", status, body)
	}

	// Another workspace sees nothing and cannot use this connector.
	other := createWorkspace(t, h, owner, "Fabric Beta")
	status, otherListing := h.do(t, http.MethodGet, "/v1/workspaces/"+other+"/integrations", owner, "")
	if status != http.StatusOK {
		t.Fatalf("other workspace list: status %d", status)
	}
	if connectors, _ := otherListing["connectors"].([]any); len(connectors) != 0 {
		t.Fatalf("other workspace saw connectors: %v", connectors)
	}
	if status, _ := h.do(t, http.MethodGet, "/v1/workspaces/"+other+"/integrations", analyst, ""); status != http.StatusForbidden {
		t.Fatalf("cross-workspace list: status %d, want 403", status)
	}

	// Receipts are visible to read roles and contain no secret.
	status, receipts := h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/integrations/receipts", analyst, "")
	if status != http.StatusOK {
		t.Fatalf("receipts: status %d", status)
	}
	raw := toJSON(t, receipts)
	if strings.Contains(raw, connectorSecret) {
		t.Fatal("receipt log leaked the secret")
	}
	if !strings.Contains(raw, "issue.create") || !strings.Contains(raw, "\"outcome\":\"ok\"") {
		t.Fatalf("receipts missing the successful action: %s", raw[:200])
	}
}

func TestToolFabricNegotiationPrepareAndSignedVerification(t *testing.T) {
	provider, writes := newFakeProvider(t)
	h := newAPIHarness(t)
	owner := bootstrapOwner(t, h)
	workspaceID := createWorkspace(t, h, owner, "Fabric Gamma")
	analyst := joinWorkspace(t, h, owner, workspaceID, "fabric-gamma@example.com", "fabric gamma password", "analyst")
	base := "/v1/workspaces/" + workspaceID + "/integrations"

	status, body := h.do(t, http.MethodPost, base, owner,
		`{"id":"github","name":"GitHub read","kind":"github","base_url":"`+provider.URL+`","auth_type":"none","scopes":["read"]}`)
	if status != http.StatusCreated {
		t.Fatalf("create connector: status %d body %v", status, body)
	}

	// Activation is an admin action; reading the workspace is not enough.
	if status, _ := h.do(t, http.MethodPost, base+"/github/negotiate", analyst, ""); status != http.StatusForbidden {
		t.Fatalf("analyst negotiate: status %d, want 403", status)
	}
	status, body = h.do(t, http.MethodPost, base+"/github/negotiate", owner, "")
	if status != http.StatusOK {
		t.Fatalf("negotiate: status %d body %v", status, body)
	}
	negotiation, _ := body["negotiation"].(map[string]any)
	capabilities, _ := negotiation["capabilities"].([]any)
	if !jsonListContains(capabilities, "repo.get") || jsonListContains(capabilities, "issue.create") {
		t.Fatalf("negotiated capabilities = %v", capabilities)
	}
	if activated, _ := negotiation["activated"].(bool); !activated {
		t.Fatalf("public read connector was not activated: %v", negotiation)
	}

	// Prepare is a review step: it describes the outbound request and records
	// nothing, so an analyst-level read permission is enough.
	beforeStatus, before := h.do(t, http.MethodGet, base+"/receipts", analyst, "")
	if beforeStatus != http.StatusOK {
		t.Fatalf("receipts before prepare: status %d body %v", beforeStatus, before)
	}
	status, body = h.do(t, http.MethodPost, base+"/prepare", analyst,
		`{"connector_id":"github","action":"repo.get","params":{"owner":"acme","repo":"demo"}}`)
	if status != http.StatusOK {
		t.Fatalf("prepare: status %d body %v", status, body)
	}
	preview, _ := body["preview"].(map[string]any)
	if ready, _ := preview["ready"].(bool); !ready {
		t.Fatalf("preview is not ready: %v", preview)
	}
	if executed, _ := body["executed"].(bool); executed {
		t.Fatal("prepare claimed to execute")
	}
	if endpoint, _ := preview["endpoint"].(string); !strings.Contains(endpoint, provider.URL+"/repos/acme/demo") {
		t.Fatalf("preview endpoint = %q", endpoint)
	}
	if digest, _ := preview["digest"].(string); digest == "" {
		t.Fatal("preview has no digest")
	}
	afterStatus, after := h.do(t, http.MethodGet, base+"/receipts", analyst, "")
	if afterStatus != http.StatusOK {
		t.Fatalf("receipts after prepare: status %d body %v", afterStatus, after)
	}
	if jsonListLen(after["receipts"]) != jsonListLen(before["receipts"]) {
		t.Fatalf("prepare produced a receipt: %v", after["receipts"])
	}

	// A write preview on a read-only connector is blocked, not silently allowed.
	status, body = h.do(t, http.MethodPost, base+"/prepare", analyst,
		`{"connector_id":"github","action":"issue.create","params":{"owner":"acme","repo":"demo","title":"Dry run"}}`)
	if status != http.StatusOK {
		t.Fatalf("prepare write: status %d body %v", status, body)
	}
	blocked, _ := body["preview"].(map[string]any)
	if ready, _ := blocked["ready"].(bool); ready {
		t.Fatalf("write preview on a read-only connector was ready: %v", blocked)
	}
	if blockers, _ := blocked["blockers"].([]any); len(blockers) == 0 {
		t.Fatalf("blocked preview has no reason: %v", blocked)
	}

	// A read executes and its receipt verifies.
	status, body = h.do(t, http.MethodPost, base+"/actions", analyst,
		`{"connector_id":"github","action":"repo.get","params":{"owner":"acme","repo":"demo"},"idempotency_key":"gamma-read-1"}`)
	if status != http.StatusOK {
		t.Fatalf("read: status %d body %v", status, body)
	}
	receipt, _ := body["receipt"].(map[string]any)
	receiptID, _ := receipt["id"].(string)
	if state, _ := receipt["status"].(string); state != "SUCCEEDED" {
		t.Fatalf("receipt status = %q, want SUCCEEDED", state)
	}
	if signature, _ := receipt["signature"].(string); signature == "" {
		t.Fatal("receipt is unsigned")
	}
	status, body = h.do(t, http.MethodGet, base+"/receipts/"+receiptID+"/verify", analyst, "")
	if status != http.StatusOK {
		t.Fatalf("verify: status %d body %v", status, body)
	}
	if verified, _ := body["verified"].(bool); !verified {
		t.Fatalf("receipt did not verify: %v", body)
	}
	if status, _ := h.do(t, http.MethodGet, base+"/receipts/rcp_missing/verify", analyst, ""); status != http.StatusNotFound {
		t.Fatalf("unknown receipt verify: status %d, want 404", status)
	}

	// A sensitive action waits for approval, carries its digest, and a rejection
	// is recorded as REJECTED without reaching the provider.
	status, body = h.do(t, http.MethodPost, base, owner,
		`{"id":"github-write","name":"GitHub write","kind":"github","base_url":"`+provider.URL+`","auth_type":"bearer","scopes":["read","write"]}`)
	if status != http.StatusCreated {
		t.Fatalf("create write connector: status %d body %v", status, body)
	}
	if status, body := h.do(t, http.MethodPost, base+"/github-write/credentials", owner,
		`{"secret":"`+connectorSecret+`"}`); status != http.StatusOK {
		t.Fatalf("write credential: status %d body %v", status, body)
	}
	if status, body := h.do(t, http.MethodPost, base+"/github-write/negotiate", owner, ""); status != http.StatusOK {
		t.Fatalf("write negotiate: status %d body %v", status, body)
	}
	status, body = h.do(t, http.MethodPost, base+"/actions", analyst,
		`{"connector_id":"github-write","action":"issue.create","params":{"owner":"acme","repo":"demo","title":"Needs approval"},"idempotency_key":"gamma-write-1"}`)
	if status != http.StatusAccepted {
		t.Fatalf("sensitive prepare: status %d body %v", status, body)
	}
	pending, _ := body["action"].(map[string]any)
	pendingID, _ := pending["id"].(string)
	if state, _ := pending["execution_status"].(string); state != "PENDING_APPROVAL" {
		t.Fatalf("execution status = %q, want PENDING_APPROVAL", state)
	}
	if digest, _ := pending["digest"].(string); digest == "" {
		t.Fatal("pending action has no digest")
	}
	if writes.Load() != 0 {
		t.Fatal("a pending action reached the provider")
	}
	status, body = h.do(t, http.MethodPost, base+"/actions/"+pendingID+"/reject", owner, "")
	if status != http.StatusOK {
		t.Fatalf("reject: status %d body %v", status, body)
	}
	rejected, _ := body["action"].(map[string]any)
	if state, _ := rejected["execution_status"].(string); state != "REJECTED" {
		t.Fatalf("rejected status = %q, want REJECTED", state)
	}
	if writes.Load() != 0 {
		t.Fatalf("rejected action reached the provider: %d writes", writes.Load())
	}

	// A receipt from one workspace is not reachable from another.
	other := createWorkspace(t, h, owner, "Fabric Delta")
	if status, _ := h.do(t, http.MethodGet, "/v1/workspaces/"+other+"/integrations/receipts/"+receiptID+"/verify", owner, ""); status != http.StatusNotFound {
		t.Fatalf("cross-workspace verify: status %d, want 404", status)
	}
}

func jsonListLen(value any) int {
	items, _ := value.([]any)
	return len(items)
}

func jsonListContains(items []any, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func toJSON(t *testing.T, value map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}
