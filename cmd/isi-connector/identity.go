package main

import (
	"errors"
	"net/http"
	"strings"

	"COS-Cybersecurity/runtime/identity"
)

// identityReady guards the identity routes when the identity store could not be
// opened. The business modules keep working with the connector token, but user
// authentication is unavailable and says so.
func (s *server) identityReady(w http.ResponseWriter) bool {
	if s.identity != nil {
		return true
	}
	reason := "the identity store is unavailable"
	if s.identityErr != nil {
		reason = reason + ": " + s.identityErr.Error()
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": reason})
	return false
}

// consoleHeader marks a request that came from the Omnibot Buddy console. Console
// requests never fall back to the shared connector token: the token stays a
// machine credential for CLI and scripts, while the application uses sessions.
const consoleHeader = "X-ISI-Console"

// identityExempt lists the routes that must work before a session exists.
func identityExempt(path string) bool {
	switch path {
	case "/v1/health", "/v1/auth/status", "/v1/auth/login", "/v1/auth/bootstrap", "/v1/auth/logout":
		return true
	}
	return false
}

// principal resolves the caller. A session token wins; otherwise the shared
// connector token is treated as the break-glass legacy principal unless
// ISI_REQUIRE_SESSION is set or the request came from the console.
func (s *server) principal(r *http.Request) (identity.Principal, bool) {
	token := strings.TrimSpace(r.Header.Get("X-ISI-Session"))
	if token == "" {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			candidate := strings.TrimSpace(auth[len("bearer "):])
			if strings.HasPrefix(candidate, "isi_ses_") {
				token = candidate
			}
		}
	}
	if token != "" && s.identity != nil {
		principal, err := s.identity.Authenticate(token)
		if err != nil {
			return identity.Principal{}, false
		}
		return principal, true
	}
	if s.requireSession || r.Header.Get(consoleHeader) == "1" {
		return identity.Principal{}, false
	}
	return identity.Principal{Legacy: true}, true
}

func actorLabel(principal identity.Principal) string {
	if principal.User != nil {
		return principal.User.Email
	}
	return "connector-token"
}

// workspaceFromPath returns the workspace a business route belongs to, or "" for
// the tenant collection itself.
func workspaceFromPath(path string) (string, bool) {
	if !strings.HasPrefix(path, "/v1/workspaces") {
		if strings.HasPrefix(path, "/v1/partnership") {
			return "default", true
		}
		return "", false
	}
	rest := strings.TrimPrefix(path, "/v1/workspaces")
	if rest == "" || rest == "/" {
		return "", true
	}
	parts := strings.Split(strings.TrimPrefix(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		return "", true
	}
	return parts[0], true
}

// requiredPermission maps a request onto the permission it needs. Sending,
// approving and testing a mailbox require the send permission; member,
// invitation, credential and key operations require admin; reads require read.
func requiredPermission(method, path string) identity.Permission {
	switch {
	case strings.Contains(path, "/integrations"):
		// Reading connectors and receipts is a workspace read. Creating a
		// connector or changing its credential needs admin, preparing an action
		// needs write, and approving or executing an external action needs the
		// separate send permission so the person who can act is not silently the
		// person who can authorize it.
		switch {
		case strings.Contains(path, "/credentials"):
			return identity.PermAdmin
		case strings.HasSuffix(path, "/negotiate"):
			// Negotiation is what activates a connector, so it is a
			// configuration change, not a read.
			return identity.PermAdmin
		case strings.HasSuffix(path, "/approve"), strings.HasSuffix(path, "/execute"), strings.HasSuffix(path, "/reject"):
			return identity.PermSend
		case method == http.MethodPost && strings.HasSuffix(path, "/integrations"):
			return identity.PermAdmin
		case method == http.MethodGet:
			return identity.PermRead
		default:
			// Requesting an action (including a sensitive one that will wait for
			// approval) is a read-level request. Approving and executing it above
			// need the send permission.
			return identity.PermRead
		}
	case strings.Contains(path, "/assistant/messages"),
		strings.Contains(path, "/avatar/design"):
		// Talking to the assistant and customizing the companion are reads of
		// the workspace: every role may ask and personalize. Neither the
		// assistant nor the design director writes business records, sends
		// email or manages members. Manual spec saves and restores are
		// configuration writes and still require write permission.
		return identity.PermRead
	case strings.Contains(path, "/members"),
		strings.Contains(path, "/invitations"),
		strings.Contains(path, "/rotate-key"),
		strings.Contains(path, "/accounts"):
		return identity.PermAdmin
	case strings.HasSuffix(path, "/send"),
		strings.HasSuffix(path, "/approve"),
		strings.Contains(path, "/verify"):
		return identity.PermSend
	case method == http.MethodGet:
		return identity.PermRead
	default:
		return identity.PermWrite
	}
}

// requireIdentity authorizes every route except the ones needed to sign in. The
// workspace-scoped business routes get per-workspace roles; installation routes
// (profiles, execution, preservation) need only an authenticated caller.
func (s *server) requireIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if identityExempt(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		workspace, scoped := workspaceFromPath(r.URL.Path)
		principal, ok := s.principal(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "authentication required: sign in to Omnibot Buddy or send X-ISI-Session with a session token",
				"code":  "session_required",
			})
			return
		}
		if !scoped {
			// Installation-level routes: any signed-in user may read them and run a
			// profile check. No tenant record is reachable from here.
			next.ServeHTTP(w, r)
			return
		}
		if workspace == "" {
			// /v1/workspaces collection: listing is filtered per caller; creating a
			// workspace is an installation-owner action.
			if r.Method == http.MethodPost && !principal.Legacy {
				if principal.User == nil || !principal.User.IsOwner {
					writeJSON(w, http.StatusForbidden, map[string]any{"error": "only an installation owner may create workspaces"})
					return
				}
			}
			next.ServeHTTP(w, r)
			return
		}
		permission := requiredPermission(r.Method, r.URL.Path)
		if !principal.Can(workspace, permission) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error":     "permission denied: this session cannot " + string(permission) + " workspace " + workspace,
				"workspace": workspace,
				"required":  string(permission),
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) registerIdentity(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /v1/auth/bootstrap", s.handleAuthBootstrap)
	mux.HandleFunc("POST /v1/auth/login", s.handleAuthLogin)
	mux.HandleFunc("POST /v1/auth/logout", s.handleAuthLogout)
	mux.HandleFunc("GET /v1/auth/me", s.handleAuthMe)
	mux.HandleFunc("GET /v1/auth/sessions", s.handleAuthSessions)
	mux.HandleFunc("DELETE /v1/auth/sessions/{id}", s.handleAuthRevokeSession)
	mux.HandleFunc("POST /v1/auth/invitations/accept", s.handleAuthAcceptInvitation)
	mux.HandleFunc("GET /v1/auth/users", s.handleAuthUsers)
	mux.HandleFunc("POST /v1/auth/users", s.handleAuthCreateUser)
	mux.HandleFunc("GET /v1/auth/audit", s.handleAuthAudit)

	mux.HandleFunc("GET /v1/workspaces/{ws}/members", s.handleWorkspaceMembers)
	mux.HandleFunc("POST /v1/workspaces/{ws}/members/invite", s.handleWorkspaceInvite)
	mux.HandleFunc("PATCH /v1/workspaces/{ws}/members/{user_id}", s.handleWorkspaceSetRole)
	mux.HandleFunc("DELETE /v1/workspaces/{ws}/members/{user_id}", s.handleWorkspaceRemoveMember)
	mux.HandleFunc("GET /v1/workspaces/{ws}/invitations", s.handleWorkspaceInvitations)
	mux.HandleFunc("GET /v1/preservation/status", s.handlePreservationStatus)
	mux.HandleFunc("POST /v1/workspaces/{ws}/rotate-key", s.handleWorkspaceRotateKey)
}

// handleAuthStatus tells the sign-in screen whether it should offer first-owner
// creation. It returns no account data.
func (s *server) handleAuthStatus(w http.ResponseWriter, _ *http.Request) {
	if s.identity == nil {
		reason := "the identity store is unavailable"
		if s.identityErr != nil {
			reason = reason + ": " + s.identityErr.Error()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"identity_available":  false,
			"bootstrap_available": false,
			"detail":              reason,
		})
		return
	}
	hasUsers, err := s.identity.HasUsers()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"identity_available":  true,
		"bootstrap_available": !hasUsers,
		"require_session":     s.requireSession,
	})
}

func (s *server) handleAuthBootstrap(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	var body struct {
		Email    string `json:"email"`
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	user, err := s.identity.Bootstrap(body.Email, body.Name, body.Password)
	if err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": user.Public()})
}

func (s *server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Label    string `json:"label"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	session, token, err := s.identity.Login(body.Email, body.Password, body.Label)
	if err != nil {
		writeIdentityError(w, err)
		return
	}
	principal, err := s.identity.Authenticate(token)
	if err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session":  session,
		"token":    token,
		"user":     principal.User.Public(),
		"role_for": principal.Memberships,
	})
}

func (s *server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	token := strings.TrimSpace(r.Header.Get("X-ISI-Session"))
	if token == "" {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			token = strings.TrimSpace(auth[len("bearer "):])
		}
	}
	if err := s.identity.Logout(token); err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

func (s *server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	if principal.Legacy {
		writeJSON(w, http.StatusOK, map[string]any{
			"legacy":   true,
			"detail":   "the shared connector token is in use; create a user and sign in to scope access",
			"session":  "",
			"role_for": map[string]string{},
		})
		return
	}
	roles := map[string]string{}
	details := []map[string]any{}
	for workspace, role := range principal.Memberships {
		roles[workspace] = string(role)
		details = append(details, map[string]any{
			"workspace":   workspace,
			"role":        role,
			"permissions": role.Permissions(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":            principal.User.Public(),
		"session_id":      principal.SessionID,
		"role_for":        roles,
		"memberships":     details,
		"require_session": s.requireSession,
	})
}

func (s *server) handleAuthSessions(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok || principal.User == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "a user session is required"})
		return
	}
	sessions, err := s.identity.Sessions(principal.User.ID, principal.SessionID)
	if err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *server) handleAuthRevokeSession(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	if err := s.identity.RevokeSession(principal, r.PathValue("id")); err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

func (s *server) handleAuthAcceptInvitation(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok || principal.User == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "sign in with the invited address first"})
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	membership, err := s.identity.AcceptInvitation(principal, body.Token)
	if err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"membership": membership})
}

func (s *server) handleAuthUsers(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	users, err := s.identity.Users(principal)
	if err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *server) handleAuthCreateUser(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok || principal.User == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "a user session is required"})
		return
	}
	var body struct {
		Email    string `json:"email"`
		Name     string `json:"name"`
		Password string `json:"password"`
		IsOwner  bool   `json:"is_owner"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	user, err := s.identity.CreateUser(principal.User.ID, body.Email, body.Name, body.Password, body.IsOwner)
	if err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": user.Public()})
}

func (s *server) handleAuthAudit(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	entries, err := s.identity.Audit(principal)
	if err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit": entries})
}

func (s *server) handleWorkspaceMembers(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	members, err := s.identity.Members(principal, r.PathValue("ws"))
	if err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (s *server) handleWorkspaceInvite(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	workspace := r.PathValue("ws")
	if s.workspaces != nil {
		if _, err := s.workspaces.Service(workspace); err != nil {
			writeOutreachError(w, err)
			return
		}
	}
	var body struct {
		Email string        `json:"email"`
		Role  identity.Role `json:"role"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	invitation, token, err := s.identity.Invite(principal, workspace, body.Email, body.Role)
	if err != nil {
		writeIdentityError(w, err)
		return
	}
	// The token is returned exactly once; only its hash is stored.
	writeJSON(w, http.StatusCreated, map[string]any{"invitation": invitation, "token": token})
}

func (s *server) handleWorkspaceSetRole(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	var body struct {
		Role identity.Role `json:"role"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if err := s.identity.SetRole(principal, r.PathValue("ws"), r.PathValue("user_id"), body.Role); err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": true})
}

func (s *server) handleWorkspaceRemoveMember(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	if err := s.identity.RemoveMember(principal, r.PathValue("ws"), r.PathValue("user_id")); err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}

func (s *server) handleWorkspaceInvitations(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	invitations, err := s.identity.Invitations(principal, r.PathValue("ws"))
	if err != nil {
		writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invitations": invitations})
}

func (s *server) handleWorkspaceRotateKey(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	if !s.workspacesReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	workspace := r.PathValue("ws")
	before, err := s.workspaces.KeyID(workspace)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	if err := s.workspaces.Rotate(workspace); err != nil {
		writeOutreachError(w, err)
		return
	}
	after, err := s.workspaces.KeyID(workspace)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	assistantBefore, assistantAfter := "not-configured", "not-configured"
	if s.assistant != nil {
		assistantBefore, assistantAfter, err = s.assistant.Rotate(workspace)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{
				"error":             "the business store was rotated, but the assistant store could not be: " + err.Error(),
				"key_id_before":     before,
				"key_id_after":      after,
				"assistant_rotated": false,
				"assistant_before":  assistantBefore,
				"assistant_after":   assistantAfter,
			})
			return
		}
	}
	avatarBefore, avatarAfter := "not-configured", "not-configured"
	if s.avatar != nil {
		avatarBefore, avatarAfter, err = s.avatar.Rotate(workspace)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{
				"error":             "the business and assistant stores were rotated, but the avatar store could not be: " + err.Error(),
				"key_id_before":     before,
				"key_id_after":      after,
				"assistant_rotated": s.assistant != nil,
				"avatar_rotated":    false,
				"avatar_before":     avatarBefore,
				"avatar_after":      avatarAfter,
			})
			return
		}
	}
	toolsBefore, toolsAfter := "not-configured", "not-configured"
	if s.tools != nil {
		toolsBefore, toolsAfter, err = s.tools.Rotate(workspace)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{
				"error":         "the other stores were rotated, but the tool fabric store could not be: " + err.Error(),
				"key_id_before": before,
				"key_id_after":  after,
				"tools_rotated": false,
				"tools_before":  toolsBefore,
				"tools_after":   toolsAfter,
			})
			return
		}
	}
	if service, err := s.workspaces.Service(workspace); err == nil {
		_ = service.RecordEvent(actorLabel(principal), "workspace.key_rotated", workspace, "data key replaced")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rotated":              true,
		"key_id_before":        before,
		"key_id_after":         after,
		"assistant_rotated":    s.assistant != nil,
		"assistant_key_before": assistantBefore,
		"assistant_key_after":  assistantAfter,
		"avatar_rotated":       s.avatar != nil,
		"avatar_key_before":    avatarBefore,
		"avatar_key_after":     avatarAfter,
		"tools_rotated":        s.tools != nil,
		"tools_key_before":     toolsBefore,
		"tools_key_after":      toolsAfter,
	})
}

func writeIdentityError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, identity.ErrInvalidRequest):
		status = http.StatusBadRequest
	case errors.Is(err, identity.ErrInvalidCredentials), errors.Is(err, identity.ErrUnauthorized):
		status = http.StatusUnauthorized
	case errors.Is(err, identity.ErrForbidden):
		status = http.StatusForbidden
	case errors.Is(err, identity.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, identity.ErrConflict):
		status = http.StatusConflict
	case errors.Is(err, identity.ErrLocked):
		status = http.StatusTooManyRequests
	}
	writeJSON(w, status, map[string]any{"error": err.Error()})
}
