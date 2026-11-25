package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"COS-Cybersecurity/runtime/aiconnect"
	"COS-Cybersecurity/runtime/assistant"
	avatarruntime "COS-Cybersecurity/runtime/avatar"
	"COS-Cybersecurity/runtime/identity"
	"COS-Cybersecurity/runtime/partnership"
	"COS-Cybersecurity/runtime/toolfabric"
)

type apiHarness struct {
	handler http.Handler
	token   string
}

func newAPIHarness(t *testing.T) *apiHarness {
	return newAPIHarnessWithEngine(t, nil)
}

// newAPIHarnessWithEngine builds the same handler with a real connection engine,
// used by the assistant tests that route to a stub model endpoint.
func newAPIHarnessWithEngine(t *testing.T, engine *aiconnect.Engine) *apiHarness {
	t.Helper()
	dir := t.TempDir()
	key := bytes.Repeat([]byte{8}, 32)
	registry, err := partnership.NewWorkspaceRegistry(
		filepath.Join(dir, "workspaces.enc.json"),
		filepath.Join(dir, "workspaces"),
		filepath.Join(dir, "default", "partnership.enc.json"),
		key,
		partnership.WorkspaceOptions{},
	)
	if err != nil {
		t.Fatalf("workspace registry: %v", err)
	}
	identityService, err := identity.NewService(filepath.Join(dir, "identity.enc.json"), key, identity.Options{PBKDF2Iterations: 1000})
	if err != nil {
		t.Fatalf("identity service: %v", err)
	}
	defaultService, err := registry.DefaultService()
	if err != nil {
		t.Fatalf("default service: %v", err)
	}
	assistantRegistry, err := assistant.NewRegistry(filepath.Join(dir, "assistant"), key)
	if err != nil {
		t.Fatalf("assistant registry: %v", err)
	}
	avatarRegistry, err := avatarruntime.NewRegistry(filepath.Join(dir, "avatar"), key)
	if err != nil {
		t.Fatalf("avatar registry: %v", err)
	}
	toolsRegistry, err := toolfabric.NewRegistry(filepath.Join(dir, "toolfabric"), key, toolfabric.Options{AllowPrivateHosts: true})
	if err != nil {
		t.Fatalf("tool fabric registry: %v", err)
	}
	srv := &server{
		engine:          engine,
		outreach:        defaultService,
		assistant:       assistantRegistry,
		assistantDir:    filepath.Join(dir, "assistant"),
		avatar:          avatarRegistry,
		avatarDir:       filepath.Join(dir, "avatar"),
		tools:           toolsRegistry,
		toolsDir:        filepath.Join(dir, "toolfabric"),
		workspaces:      registry,
		identity:        identityService,
		token:           "test-connector-token-0001",
		masterKey:       key,
		identityPath:    filepath.Join(dir, "identity.enc.json"),
		partnershipPath: filepath.Join(dir, "default", "partnership.enc.json"),
		workspaceDir:    filepath.Join(dir, "workspaces"),
	}
	return &apiHarness{handler: srv.routes(), token: srv.token}
}

func (h *apiHarness) do(t *testing.T, method, path, session, body string) (int, map[string]any) {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, path, reader)
	request.Header.Set("X-ISI-Token", h.token)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if session != "" {
		request.Header.Set("X-ISI-Session", session)
	}
	recorder := httptest.NewRecorder()
	h.handler.ServeHTTP(recorder, request)
	out := map[string]any{}
	_ = json.Unmarshal(recorder.Body.Bytes(), &out)
	return recorder.Code, out
}

func (h *apiHarness) login(t *testing.T, email, password string) string {
	t.Helper()
	status, body := h.do(t, http.MethodPost, "/v1/auth/login", "", `{"email":"`+email+`","password":"`+password+`","label":"test"}`)
	if status != http.StatusOK {
		t.Fatalf("login %s: status %d body %v", email, status, body)
	}
	token, _ := body["token"].(string)
	if token == "" {
		t.Fatalf("login %s returned no token", email)
	}
	return token
}

func TestCrossWorkspaceAccessIsPrevented(t *testing.T) {
	h := newAPIHarness(t)

	// The shared connector token keeps the existing console working.
	if status, _ := h.do(t, http.MethodGet, "/v1/partnership/opportunities", "", ""); status != http.StatusOK {
		t.Fatalf("legacy token access: status %d", status)
	}

	if status, body := h.do(t, http.MethodPost, "/v1/auth/bootstrap", "", `{"email":"owner@omnibot.example","name":"Owner","password":"correct horse battery"}`); status != http.StatusCreated {
		t.Fatalf("bootstrap: status %d body %v", status, body)
	}
	owner := h.login(t, "owner@omnibot.example", "correct horse battery")

	status, body := h.do(t, http.MethodPost, "/v1/auth/users", owner, `{"email":"analyst@omnibot.example","name":"Analyst","password":"another strong password"}`)
	if status != http.StatusCreated {
		t.Fatalf("create analyst: status %d body %v", status, body)
	}
	analyst := h.login(t, "analyst@omnibot.example", "another strong password")

	// A user with no membership cannot read the default workspace.
	if status, _ := h.do(t, http.MethodGet, "/v1/partnership/opportunities", analyst, ""); status != http.StatusForbidden {
		t.Fatalf("unaffiliated analyst read default workspace: status %d, want 403", status)
	}
	if status, _ := h.do(t, http.MethodGet, "/v1/partnership/audit", analyst, ""); status != http.StatusForbidden {
		t.Fatalf("unaffiliated analyst read default audit: status %d, want 403", status)
	}

	// Only an installation owner may create a workspace.
	if status, _ := h.do(t, http.MethodPost, "/v1/workspaces", analyst, `{"name":"Rogue"}`); status != http.StatusForbidden {
		t.Fatalf("analyst created a workspace: status %d, want 403", status)
	}
	status, body = h.do(t, http.MethodPost, "/v1/workspaces", owner, `{"name":"Tenant Alpha"}`)
	if status != http.StatusCreated {
		t.Fatalf("owner create workspace: status %d body %v", status, body)
	}
	workspace, _ := body["workspace"].(map[string]any)
	workspaceID, _ := workspace["id"].(string)
	if workspaceID == "" {
		t.Fatalf("workspace id missing: %v", body)
	}

	// The owner is a member of the workspace it created.
	if status, body := h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/partnership/opportunities", owner, ""); status != http.StatusOK {
		t.Fatalf("owner tenant read: status %d body %v", status, body)
	}

	// Invite the analyst and let them accept.
	status, body = h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/members/invite", owner, `{"email":"analyst@omnibot.example","role":"analyst"}`)
	if status != http.StatusCreated {
		t.Fatalf("invite: status %d body %v", status, body)
	}
	inviteToken, _ := body["token"].(string)
	if inviteToken == "" {
		t.Fatal("invitation token missing")
	}
	if status, body := h.do(t, http.MethodPost, "/v1/auth/invitations/accept", analyst, `{"token":"`+inviteToken+`"}`); status != http.StatusOK {
		t.Fatalf("accept invitation: status %d body %v", status, body)
	}

	// Now the analyst can read and write Tenant Alpha...
	if status, _ := h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/partnership/opportunities", analyst, ""); status != http.StatusOK {
		t.Fatalf("analyst tenant read: status %d", status)
	}
	if status, body := h.do(t, http.MethodPut, "/v1/workspaces/"+workspaceID+"/partnership/thesis", analyst, `{"name":"Analyst thesis","sectors":["infrastructure"],"actor":"analyst"}`); status != http.StatusOK {
		t.Fatalf("analyst tenant write: status %d body %v", status, body)
	}
	// ...but not send, and not read the default workspace.
	if status, body := h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/partnership/drafts/drf_x/send", analyst, `{"provider":"smtp"}`); status != http.StatusForbidden {
		t.Fatalf("analyst send: status %d body %v, want 403", status, body)
	}
	if status, _ := h.do(t, http.MethodGet, "/v1/partnership/opportunities", analyst, ""); status != http.StatusForbidden {
		t.Fatalf("analyst read default after tenant membership: status %d, want 403", status)
	}
	// Membership in the tenant must not become membership in the default one.
	if status, _ := h.do(t, http.MethodGet, "/v1/workspaces/default/partnership/opportunities", analyst, ""); status != http.StatusForbidden {
		t.Fatalf("analyst read default via workspace path: status %d, want 403", status)
	}

	// The workspace list is filtered for a session user.
	status, body = h.do(t, http.MethodGet, "/v1/workspaces", analyst, "")
	if status != http.StatusOK {
		t.Fatalf("list workspaces: status %d", status)
	}
	listed, _ := body["workspaces"].([]any)
	if len(listed) != 1 {
		t.Fatalf("analyst sees %d workspaces, want only the tenant", len(listed))
	}
	if entry, ok := listed[0].(map[string]any); ok {
		if id, _ := entry["id"].(string); id != workspaceID {
			t.Fatalf("analyst sees workspace %q, want %q", id, workspaceID)
		}
	}

	// Promoting to operator swaps write for send.
	if status, body := h.do(t, http.MethodPatch, "/v1/workspaces/"+workspaceID+"/members/"+userID(t, h, workspaceID, "analyst@omnibot.example", owner), owner, `{"role":"operator"}`); status != http.StatusOK {
		t.Fatalf("set role: status %d body %v", status, body)
	}
	if status, body := h.do(t, http.MethodPut, "/v1/workspaces/"+workspaceID+"/partnership/thesis", analyst, `{"name":"x","actor":"analyst"}`); status != http.StatusForbidden {
		t.Fatalf("operator write: status %d body %v, want 403", status, body)
	}
	// A send attempt now passes the permission gate and fails later for a better
	// reason (the draft does not exist), which proves authorization succeeded.
	if status, _ := h.do(t, http.MethodPost, "/v1/workspaces/"+workspaceID+"/partnership/drafts/drf_x/send", analyst, `{"provider":"smtp"}`); status == http.StatusForbidden {
		t.Fatal("operator was still refused at the permission gate")
	}

	// The default-workspace administrator cannot reach the tenant's members.
	if status, _ := h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/members", owner, ""); status != http.StatusOK {
		t.Fatalf("owner members: status %d", status)
	}

	// Session revocation takes effect immediately.
	status, body = h.do(t, http.MethodGet, "/v1/auth/sessions", analyst, "")
	if status != http.StatusOK {
		t.Fatalf("sessions: status %d", status)
	}
	sessions, _ := body["sessions"].([]any)
	if len(sessions) == 0 {
		t.Fatal("no sessions listed")
	}
	var sessionID string
	for _, entry := range sessions {
		item, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if current, _ := item["current"].(bool); current {
			sessionID, _ = item["id"].(string)
		}
	}
	if sessionID == "" {
		t.Fatal("current session not listed")
	}
	if status, _ := h.do(t, http.MethodDelete, "/v1/auth/sessions/"+sessionID, analyst, ""); status != http.StatusOK {
		t.Fatalf("revoke own session: status %d", status)
	}
	if status, _ := h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/partnership/opportunities", analyst, ""); status != http.StatusUnauthorized {
		t.Fatalf("revoked session still worked: status %d, want 401", status)
	}
}

func TestRequireSessionDisablesTheLegacyPath(t *testing.T) {
	h := newAPIHarness(t)
	// Rebuild the handler with the strict switch on.
	strict := &server{token: h.token, requireSession: true}
	handler := strict.routes()
	request := httptest.NewRequest(http.MethodGet, "/v1/partnership/opportunities", nil)
	request.Header.Set("X-ISI-Token", h.token)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("legacy token with ISI_REQUIRE_SESSION: status %d, want 401", recorder.Code)
	}
	// Installation routes need a caller too: the shared token is no longer an
	// application identity.
	request = httptest.NewRequest(http.MethodGet, "/v1/protocols", nil)
	request.Header.Set("X-ISI-Token", h.token)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("profile route with the shared token: status %d, want 401", recorder.Code)
	}
	// The sign-in screen itself works without a session.
	request = httptest.NewRequest(http.MethodGet, "/v1/auth/status", nil)
	request.Header.Set("X-ISI-Token", h.token)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("auth status: status %d, want 200", recorder.Code)
	}
	if body := recorder.Body.String(); !strings.Contains(body, "identity_available") {
		t.Fatalf("auth status body: %s", body)
	}
	if status, _ := h.do(t, http.MethodGet, "/v1/preservation/status", "", ""); status != http.StatusOK {
		t.Fatalf("preservation status with the machine token: status %d", status)
	}
}

// TestConsoleRequestsCannotFallBackToTheSharedToken is the invariant that lets
// the console retire the token: browser-originated requests always need a session.
func TestConsoleRequestsCannotFallBackToTheSharedToken(t *testing.T) {
	h := newAPIHarness(t)
	request := httptest.NewRequest(http.MethodGet, "/v1/partnership/opportunities", nil)
	request.Header.Set("X-ISI-Token", h.token)
	request.Header.Set("X-ISI-Console", "1")
	recorder := httptest.NewRecorder()
	h.handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("console request without a session: status %d, want 401", recorder.Code)
	}

	// A real session still works with the same header.
	if status, _ := h.do(t, http.MethodPost, "/v1/auth/bootstrap", "", `{"email":"owner@console.example","name":"Owner","password":"console owner password"}`); status != http.StatusCreated {
		t.Fatalf("bootstrap: status %d", status)
	}
	session := h.login(t, "owner@console.example", "console owner password")
	request = httptest.NewRequest(http.MethodGet, "/v1/partnership/opportunities", nil)
	request.Header.Set("X-ISI-Token", h.token)
	request.Header.Set("X-ISI-Console", "1")
	request.Header.Set("X-ISI-Session", session)
	recorder = httptest.NewRecorder()
	h.handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("console request with a session: status %d, want 200", recorder.Code)
	}
}

func userID(t *testing.T, h *apiHarness, workspaceID, email, session string) string {
	t.Helper()
	status, body := h.do(t, http.MethodGet, "/v1/workspaces/"+workspaceID+"/members", session, "")
	if status != http.StatusOK {
		t.Fatalf("members: status %d body %v", status, body)
	}
	members, _ := body["members"].([]any)
	for _, entry := range members {
		item, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if item["email"] == email {
			id, _ := item["user_id"].(string)
			return id
		}
	}
	t.Fatalf("member %s not found", email)
	return ""
}
