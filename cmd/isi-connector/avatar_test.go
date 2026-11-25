package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

func avatarSpecOf(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	spec, _ := body["spec"].(map[string]any)
	if spec == nil {
		t.Fatalf("no spec in %v", body)
	}
	return spec
}

func TestAvatarConfigurationIsVersionedAndIsolated(t *testing.T) {
	h := newAPIHarness(t)
	owner := bootstrapOwner(t, h)
	workspaceID := createWorkspace(t, h, owner, "Avatar Alpha")

	status, body := h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/avatar", owner, "")
	if status != http.StatusOK {
		t.Fatalf("get: status %d body %v", status, body)
	}
	if form, _ := avatarSpecOf(t, body)["form"].(string); form != "hologram" {
		t.Fatalf("default form = %q", form)
	}
	engine, _ := body["engine"].(map[string]any)
	if webgl, _ := engine["webgl"].(bool); !webgl {
		t.Fatalf("engine = %v, want webgl", engine)
	}
	assets, _ := engine["assets"].(map[string]any)
	if generation, _ := assets["generation"].(bool); generation {
		t.Fatal("asset generation is claimed but not implemented")
	}
	if versions, _ := body["versions"].([]any); len(versions) != 1 {
		t.Fatalf("versions = %v, want one default", body["versions"])
	}

	status, body = h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/avatar/design", owner,
		`{"prompt":"Turn into a silver android with glowing blue eyes, floating particles and a nebula background"}`)
	if status != http.StatusOK {
		t.Fatalf("design: status %d body %v", status, body)
	}
	result, _ := body["result"].(map[string]any)
	if applied, _ := result["applied"].(bool); !applied {
		t.Fatalf("design was not applied: %v", result)
	}
	spec := avatarSpecOf(t, body)
	if form, _ := spec["form"].(string); form != "android" {
		t.Fatalf("form = %q, want android", form)
	}
	if changes, _ := body["changes"].([]any); len(changes) < 3 {
		t.Fatalf("changes = %v", body["changes"])
	}
	versions, _ := body["versions"].([]any)
	if len(versions) != 2 {
		t.Fatalf("versions = %d, want 2", len(versions))
	}

	// Invalid manual spec is rejected.
	bad, _ := json.Marshal(map[string]any{"spec": map[string]any{"format": "omnibot-avatar/v1", "form": "dragon"}})
	if status, _ := h.do(t, http.MethodPut, "/v1/workspaces/"+workspaceID+"/avatar", owner, string(bad)); status != http.StatusBadRequest {
		t.Fatalf("invalid spec: status %d, want 400", status)
	}

	// Restore the original look; it is stored forward, not rewritten.
	status, body = h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/avatar/restore", owner, `{"revision":1}`)
	if status != http.StatusOK {
		t.Fatalf("restore: status %d body %v", status, body)
	}
	if form, _ := avatarSpecOf(t, body)["form"].(string); form != "hologram" {
		t.Fatalf("restored form = %q", form)
	}
	versions, _ = body["versions"].([]any)
	if len(versions) != 3 {
		t.Fatalf("versions after restore = %d, want 3", len(versions))
	}

	// Another workspace keeps its own default and cannot see this history.
	other := createWorkspace(t, h, owner, "Avatar Beta")
	status, body = h.do(t, http.MethodGet, "/v1/workspaces/"+other+"/avatar", owner, "")
	if status != http.StatusOK {
		t.Fatalf("other get: status %d", status)
	}
	if form, _ := avatarSpecOf(t, body)["form"].(string); form != "hologram" {
		t.Fatalf("other workspace form = %q", form)
	}
	if versions, _ := body["versions"].([]any); len(versions) != 1 {
		t.Fatalf("other workspace versions = %d, want its own single default", len(versions))
	}
}

func TestAvatarPolicyBlocksContentBeforeStorage(t *testing.T) {
	h := newAPIHarness(t)
	owner := bootstrapOwner(t, h)
	workspaceID := createWorkspace(t, h, owner, "Avatar Policy")

	status, body := h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/avatar", owner, "")
	if status != http.StatusOK {
		t.Fatalf("get: status %d", status)
	}
	spec := avatarSpecOf(t, body)
	spec["edition"] = "youth"
	spec["age_band"] = "teen"
	payload, _ := json.Marshal(map[string]any{"spec": spec})
	if status, body := h.do(t, http.MethodPut, "/v1/workspaces/"+workspaceID+"/avatar", owner, string(payload)); status != http.StatusOK {
		t.Fatalf("save youth spec: status %d body %v", status, body)
	}

	status, body = h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/avatar/design", owner, `{"prompt":"make the outfit nude and explicit"}`)
	if status != http.StatusOK {
		t.Fatalf("design: status %d body %v", status, body)
	}
	decision, _ := body["decision"].(map[string]any)
	if allowed, _ := decision["allowed"].(bool); allowed {
		t.Fatalf("policy allowed a sexualized youth prompt: %v", decision)
	}
	result, _ := body["result"].(map[string]any)
	if applied, _ := result["applied"].(bool); applied {
		t.Fatal("a refused prompt was applied")
	}
	if versions, _ := body["versions"].([]any); len(versions) != 2 {
		t.Fatalf("versions = %d, want the refusal to store nothing", len(versions))
	}
}

func TestAvatarDesignIsAvailableToReadRolesButManualSaveIsNot(t *testing.T) {
	h := newAPIHarness(t)
	owner := bootstrapOwner(t, h)
	workspaceID := createWorkspace(t, h, owner, "Avatar Roles")
	// The operator role reads and asks but cannot write configuration.
	operator := joinWorkspace(t, h, owner, workspaceID, "avatar-operator@example.com", "operator avatar password", "operator")

	if status, body := h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/avatar/design", operator, `{"prompt":"give it silver armour"}`); status != http.StatusOK {
		t.Fatalf("operator design: status %d body %v", status, body)
	}
	status, body := h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/avatar", operator, "")
	if status != http.StatusOK {
		t.Fatalf("analyst get: status %d", status)
	}
	payload, _ := json.Marshal(map[string]any{"spec": avatarSpecOf(t, body)})
	if status, _ := h.do(t, http.MethodPut, "/v1/workspaces/"+workspaceID+"/avatar", operator, string(payload)); status != http.StatusForbidden {
		t.Fatalf("operator manual save: status %d, want 403", status)
	}
}
