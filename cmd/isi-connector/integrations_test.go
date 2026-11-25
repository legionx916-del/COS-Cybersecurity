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

func toJSON(t *testing.T, value map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}
