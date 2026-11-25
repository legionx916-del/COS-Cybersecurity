package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func createWorkspace(t *testing.T, h *apiHarness, owner, name string) string {
	t.Helper()
	status, body := h.do(t, http.MethodPost, "/v1/workspaces", owner, `{"name":"`+name+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("create workspace: status %d body %v", status, body)
	}
	workspace, _ := body["workspace"].(map[string]any)
	id, _ := workspace["id"].(string)
	if id == "" {
		t.Fatalf("workspace id missing: %v", body)
	}
	return id
}

// joinWorkspace creates a user, invites them with a role and accepts the
// invitation, returning their signed-in session.
func joinWorkspace(t *testing.T, h *apiHarness, owner, workspaceID, email, password string, role string) string {
	t.Helper()
	status, body := h.do(t, http.MethodPost, "/v1/auth/users", owner, `{"email":"`+email+`","name":"Member","password":"`+password+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("create %s: status %d body %v", email, status, body)
	}
	session := h.login(t, email, password)
	status, body = h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/members/invite", owner, `{"email":"`+email+`","role":"`+role+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("invite %s: status %d body %v", email, status, body)
	}
	inviteToken, _ := body["token"].(string)
	if inviteToken == "" {
		t.Fatalf("invitation token missing for %s", email)
	}
	if status, body := h.do(t, http.MethodPost, "/v1/auth/invitations/accept", session, `{"token":"`+inviteToken+`"}`); status != http.StatusOK {
		t.Fatalf("accept invitation %s: status %d body %v", email, status, body)
	}
	return session
}

func askAssistant(t *testing.T, h *apiHarness, session, workspaceID, body string) (int, map[string]any) {
	t.Helper()
	return h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/assistant/messages", session, body)
}

// TestAssistantFollowsWorkspaceRoles walks the assistant through owner, operator
// and analyst sessions. The operator may ask but not edit or delete; the analyst
// may edit and delete but not send.
func TestAssistantFollowsWorkspaceRoles(t *testing.T) {
	h := newAPIHarness(t)
	if status, body := h.do(t, http.MethodPost, "/v1/auth/bootstrap", "", `{"email":"owner@omnibot.example","name":"Owner","password":"assistant owner password"}`); status != http.StatusCreated {
		t.Fatalf("bootstrap: status %d body %v", status, body)
	}
	owner := h.login(t, "owner@omnibot.example", "assistant owner password")
	workspaceID := createWorkspace(t, h, owner, "Assistant Alpha")

	// No model is connected in this harness, so the reply must be labelled as a
	// recorded briefing rather than a model answer.
	status, body := askAssistant(t, h, owner, workspaceID, `{"message":"What needs attention?"}`)
	if status != http.StatusOK {
		t.Fatalf("owner ask: status %d body %v", status, body)
	}
	result, _ := body["result"].(map[string]any)
	if mode, _ := result["mode"].(string); mode != "briefing" {
		t.Fatalf("mode = %q, want briefing without a model", mode)
	}
	reply, _ := result["reply"].(map[string]any)
	text, _ := reply["text"].(string)
	if !strings.Contains(text, "No language model is connected") {
		t.Fatalf("reply did not label itself: %s", text)
	}
	conversation, _ := result["conversation"].(map[string]any)
	conversationID, _ := conversation["id"].(string)
	if conversationID == "" {
		t.Fatalf("conversation id missing: %v", result)
	}

	// The recorded context is role-aware.
	status, body = h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/assistant/context", owner, "")
	if status != http.StatusOK {
		t.Fatalf("owner context: status %d body %v", status, body)
	}
	if role, _ := body["role"].(string); role != "owner" {
		t.Fatalf("owner role = %q", role)
	}
	capabilities := capabilityText(body)
	if !strings.Contains(capabilities, "manage members, credentials and workspace keys") {
		t.Fatalf("owner capabilities are missing admin work: %s", capabilities)
	}
	briefing, _ := body["briefing"].(map[string]any)
	models, _ := briefing["models"].(map[string]any)
	if ready, _ := models["ready"].(float64); ready != 0 {
		t.Fatalf("model ready = %v, want 0", models["ready"])
	}

	// An empty message is rejected before anything is stored.
	if status, _ := askAssistant(t, h, owner, workspaceID, `{"message":"   "}`); status != http.StatusBadRequest {
		t.Fatalf("empty assistant message: status %d, want 400", status)
	}
	// An unknown conversation is a 404, not a new thread.
	if status, _ := askAssistant(t, h, owner, workspaceID, `{"message":"hi","conversation_id":"cnv_missing"}`); status != http.StatusNotFound {
		t.Fatalf("unknown conversation: status %d, want 404", status)
	}
	// Unknown workspaces are refused by the permission gate before any assistant
	// store is opened (the owner has no membership in a workspace that does not
	// exist).
	if status, _ := h.do(t, http.MethodGet, "/v1/workspaces/wsp_missing/assistant/context", owner, ""); status != http.StatusForbidden {
		t.Fatalf("unknown workspace: status %d, want 403", status)
	}

	operator := joinWorkspace(t, h, owner, workspaceID, "operator@omnibot.example", "operator password 01", "operator")
	status, body = h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/assistant/context", operator, "")
	if status != http.StatusOK {
		t.Fatalf("operator context: status %d body %v", status, body)
	}
	if role, _ := body["role"].(string); role != "operator" {
		t.Fatalf("operator role = %q", role)
	}
	operatorCapabilities := capabilityText(body)
	if !strings.Contains(operatorCapabilities, "approve and send outreach") {
		t.Fatalf("operator capabilities lost sending: %s", operatorCapabilities)
	}
	if !strings.Contains(operatorCapabilities, "cannot edit business records") {
		t.Fatalf("operator capabilities did not state the limit: %s", operatorCapabilities)
	}

	// An operator may ask...
	status, body = askAssistant(t, h, operator, workspaceID, `{"message":"What is in the pipeline?"}`)
	if status != http.StatusOK {
		t.Fatalf("operator ask: status %d body %v", status, body)
	}
	operatorConversation := conversationIDFrom(t, body)
	// ...but not edit records or delete the thread.
	if status, body := h.do(t, http.MethodPut, "/v1/workspaces/"+workspaceID+"/partnership/thesis", operator, `{"name":"Operator thesis","sectors":["x"],"actor":"operator"}`); status != http.StatusForbidden {
		t.Fatalf("operator thesis write: status %d body %v, want 403", status, body)
	}
	if status, body := h.do(t, http.MethodDelete, "/v1/workspaces/"+workspaceID+"/assistant/conversations/"+operatorConversation, operator, ""); status != http.StatusForbidden {
		t.Fatalf("operator delete conversation: status %d body %v, want 403", status, body)
	}

	analyst := joinWorkspace(t, h, owner, workspaceID, "analyst@omnibot.example", "analyst password 01", "analyst")
	status, body = askAssistant(t, h, analyst, workspaceID, `{"message":"Summarize the follow-ups"}`)
	if status != http.StatusOK {
		t.Fatalf("analyst ask: status %d body %v", status, body)
	}
	analystConversation := conversationIDFrom(t, body)
	if status, body := h.do(t, http.MethodDelete, "/v1/workspaces/"+workspaceID+"/assistant/conversations/"+analystConversation, analyst, ""); status != http.StatusOK {
		t.Fatalf("analyst delete conversation: status %d body %v, want 200", status, body)
	}
	if status, body := h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/partnership/drafts/drf_x/send", analyst, `{"provider":"smtp"}`); status != http.StatusForbidden {
		t.Fatalf("analyst send: status %d body %v, want 403", status, body)
	}

	// A conversation in another workspace is unreachable for a tenant member.
	status, body = askAssistant(t, h, owner, "default", `{"message":"default workspace thread"}`)
	if status != http.StatusOK {
		t.Fatalf("owner default ask: status %d body %v", status, body)
	}
	defaultConversation := conversationIDFrom(t, body)
	if status, _ := h.do(t, http.MethodGet, "/v1/workspaces/default/assistant/conversations/"+defaultConversation, analyst, ""); status != http.StatusForbidden {
		t.Fatalf("analyst read default conversation: status %d, want 403", status)
	}

	// Conversation lists never leak across workspaces.
	status, body = h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/assistant/conversations", analyst, "")
	if status != http.StatusOK {
		t.Fatalf("analyst list: status %d", status)
	}
	list, _ := body["conversations"].([]any)
	for _, entry := range list {
		item, _ := entry.(map[string]any)
		if id, _ := item["id"].(string); id == defaultConversation {
			t.Fatalf("workspace list leaked %q from the default workspace", id)
		}
	}

	// Revoking the operator's session closes the assistant immediately.
	status, body = h.do(t, http.MethodGet, "/v1/auth/sessions", operator, "")
	if status != http.StatusOK {
		t.Fatalf("operator sessions: status %d", status)
	}
	sessionID := ""
	sessions, _ := body["sessions"].([]any)
	for _, entry := range sessions {
		item, _ := entry.(map[string]any)
		if current, _ := item["current"].(bool); current {
			sessionID, _ = item["id"].(string)
		}
	}
	if sessionID == "" {
		t.Fatal("operator current session not listed")
	}
	if status, _ := h.do(t, http.MethodDelete, "/v1/auth/sessions/"+sessionID, operator, ""); status != http.StatusOK {
		t.Fatalf("revoke operator session: status %d", status)
	}
	if status, _ := askAssistant(t, h, operator, workspaceID, `{"message":"still here?"}`); status != http.StatusUnauthorized {
		t.Fatalf("revoked operator ask: status %d, want 401", status)
	}

	// A console-marked request with only the shared token cannot ask either.
	request := httptest.NewRequest(http.MethodPost, "/v1/workspaces/"+workspaceID+"/assistant/messages", strings.NewReader(`{"message":"token only"}`))
	request.Header.Set("X-ISI-Token", h.token)
	request.Header.Set("X-ISI-Console", "1")
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	h.handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("console token-only ask: status %d, want 401", recorder.Code)
	}

	// Regression: the four earlier milestones still answer on a session.
	for _, probe := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/v1/workspaces/" + workspaceID + "/partnership/forecast", ""},
		{http.MethodGet, "/v1/workspaces/" + workspaceID + "/partnership/follow-ups", ""},
		{http.MethodPost, "/v1/workspaces/" + workspaceID + "/partnership/next-actions", `{"limit":3}`},
		{http.MethodGet, "/v1/workspaces/" + workspaceID + "/partnership/negotiations", ""},
		{http.MethodGet, "/v1/workspaces/" + workspaceID + "/partnership/market-signals", ""},
		{http.MethodGet, "/v1/workspaces/" + workspaceID + "/partnership/drafts", ""},
		{http.MethodGet, "/v1/auth/me", ""},
		{http.MethodGet, "/v1/preservation/status", ""},
	} {
		if status, body := h.do(t, probe.method, probe.path, owner, probe.body); status != http.StatusOK {
			t.Fatalf("regression %s %s: status %d body %v", probe.method, probe.path, status, body)
		}
	}
}

func capabilityText(body map[string]any) string {
	raw, _ := body["capabilities"].([]any)
	parts := make([]string, 0, len(raw))
	for _, entry := range raw {
		if text, ok := entry.(string); ok {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " · ")
}

func conversationIDFrom(t *testing.T, body map[string]any) string {
	t.Helper()
	result, _ := body["result"].(map[string]any)
	conversation, _ := result["conversation"].(map[string]any)
	id, _ := conversation["id"].(string)
	if id == "" {
		t.Fatalf("conversation id missing: %v", body)
	}
	return id
}
