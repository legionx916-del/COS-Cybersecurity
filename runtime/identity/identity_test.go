package identity

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type harness struct {
	service *Service
	clock   *time.Time
	path    string
	key     []byte
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	clock := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	key := bytes.Repeat([]byte{5}, 32)
	path := filepath.Join(dir, "identity.enc.json")
	service, err := NewService(path, key, Options{
		Now:              func() time.Time { return clock },
		SessionTTL:       12 * time.Hour,
		PBKDF2Iterations: 1000,
	})
	if err != nil {
		t.Fatalf("new identity service: %v", err)
	}
	return &harness{service: service, clock: &clock, path: path, key: key}
}

func (h *harness) bootstrap(t *testing.T, email string) (User, Principal) {
	t.Helper()
	user, err := h.service.Bootstrap(email, "Owner "+email, "correct horse battery")
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	_, token, err := h.service.Login(email, "correct horse battery", "test")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	principal, err := h.service.Authenticate(token)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	return user, principal
}

func TestBootstrapCreatesOneOwnerAndOneDefaultMembership(t *testing.T) {
	h := newHarness(t)
	if hasUsers, err := h.service.HasUsers(); err != nil || hasUsers {
		t.Fatalf("fresh install has users: %v %t", err, hasUsers)
	}
	user, principal := h.bootstrap(t, "owner@omnibot.example")
	if !user.IsOwner {
		t.Fatal("bootstrap user is not an owner")
	}
	if principal.RoleFor("default") != RoleOwner {
		t.Fatalf("default role = %q, want owner", principal.RoleFor("default"))
	}
	if _, err := h.service.Bootstrap("second@omnibot.example", "Second", "another good password"); !errors.Is(err, ErrConflict) {
		t.Fatalf("second bootstrap: err = %v, want conflict", err)
	}
	for _, weak := range []string{"short", ""} {
		if _, err := h.service.Bootstrap("x@y.example", "X", weak); !errors.Is(err, ErrInvalidRequest) {
			t.Fatalf("weak password %q: err = %v", weak, err)
		}
	}
}

func TestLoginSessionsRevocationAndExpiry(t *testing.T) {
	h := newHarness(t)
	_, principal := h.bootstrap(t, "owner@omnibot.example")

	if _, _, err := h.service.Login("owner@omnibot.example", "wrong password here", "test"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: err = %v", err)
	}
	if _, _, err := h.service.Login("missing@omnibot.example", "correct horse battery", "test"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown user: err = %v", err)
	}

	view, token, err := h.service.Login("owner@omnibot.example", "correct horse battery", "laptop")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if view.ID == "" || token == "" {
		t.Fatal("login returned no session or token")
	}
	sessions, err := h.service.Sessions(principal.User.ID, principal.SessionID)
	if err != nil {
		t.Fatalf("sessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions = %d, want 2", len(sessions))
	}
	for _, session := range sessions {
		if session.ID == view.ID && session.Current {
			t.Fatal("a non-current session was marked current")
		}
		if session.ID == principal.SessionID && !session.Current {
			t.Fatal("the current session was not marked current")
		}
	}

	if err := h.service.RevokeSession(principal, view.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := h.service.Authenticate(token); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("revoked session: err = %v, want unauthorized", err)
	}

	// Expiry is checked against the clock, not wall time.
	_, fresh, err := h.service.Login("owner@omnibot.example", "correct horse battery", "temporary")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	*h.clock = h.clock.Add(13 * time.Hour)
	if _, err := h.service.Authenticate(fresh); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expired session: err = %v, want unauthorized", err)
	}
	if err := h.service.Logout(fresh); err != nil {
		t.Fatalf("logout: %v", err)
	}
}

func TestRepeatedFailuresLockTheAccountTemporarily(t *testing.T) {
	h := newHarness(t)
	h.bootstrap(t, "owner@omnibot.example")
	for attempt := 0; attempt < 5; attempt++ {
		if _, _, err := h.service.Login("owner@omnibot.example", "definitely wrong", "test"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: err = %v", attempt, err)
		}
	}
	if _, _, err := h.service.Login("owner@omnibot.example", "correct horse battery", "test"); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked account: err = %v, want ErrLocked", err)
	}
	*h.clock = h.clock.Add(6 * time.Minute)
	if _, _, err := h.service.Login("owner@omnibot.example", "correct horse battery", "test"); err != nil {
		t.Fatalf("after lockout window: %v", err)
	}
}

func TestInvitationsAddMembersAndAreSingleUse(t *testing.T) {
	h := newHarness(t)
	owner, ownerPrincipal := h.bootstrap(t, "owner@omnibot.example")
	if _, err := h.service.CreateUser(owner.ID, "analyst@omnibot.example", "Analyst", "another strong password", false); err != nil {
		t.Fatalf("create user: %v", err)
	}
	_, analystToken, err := h.service.Login("analyst@omnibot.example", "another strong password", "test")
	if err != nil {
		t.Fatalf("analyst login: %v", err)
	}
	analyst, err := h.service.Authenticate(analystToken)
	if err != nil {
		t.Fatalf("analyst authenticate: %v", err)
	}
	if analyst.RoleFor("default") != "" {
		t.Fatal("a new user was granted a workspace automatically")
	}

	invite, token, err := h.service.Invite(ownerPrincipal, "default", "analyst@omnibot.example", RoleAnalyst)
	if err != nil {
		t.Fatalf("invite: %v", err)
	}
	if invite.Email != "analyst@omnibot.example" || invite.Role != RoleAnalyst {
		t.Fatalf("invitation = %+v", invite)
	}
	if _, err := h.service.AcceptInvitation(ownerPrincipal, token); !errors.Is(err, ErrForbidden) {
		t.Fatalf("wrong email accepted the invitation: err = %v", err)
	}
	membership, err := h.service.AcceptInvitation(analyst, token)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if membership.Role != RoleAnalyst || membership.WorkspaceID != "default" {
		t.Fatalf("membership = %+v", membership)
	}
	if _, err := h.service.AcceptInvitation(analyst, token); !errors.Is(err, ErrConflict) {
		t.Fatalf("reused invitation: err = %v", err)
	}

	refreshed, err := h.service.Authenticate(analystToken)
	if err != nil {
		t.Fatalf("re-authenticate: %v", err)
	}
	if refreshed.RoleFor("default") != RoleAnalyst {
		t.Fatalf("role after accepting = %q", refreshed.RoleFor("default"))
	}
	members, err := h.service.Members(ownerPrincipal, "default")
	if err != nil {
		t.Fatalf("members: %v", err)
	}
	if len(members) != 2 {
		t.Fatalf("members = %+v, want two", members)
	}
}

func TestRolePermissionsEnforceSeparationOfDuties(t *testing.T) {
	cases := []struct {
		role    Role
		perm    Permission
		allowed bool
	}{
		{RoleOwner, PermMembers, true},
		{RoleOwner, "delete", true},
		{RoleAdmin, PermMembers, true},
		{RoleAdmin, "delete", false},
		{RoleManager, PermSend, true},
		{RoleManager, PermMembers, false},
		{RoleAnalyst, PermWrite, true},
		{RoleAnalyst, PermSend, false},
		{RoleOperator, PermSend, true},
		{RoleOperator, PermWrite, false},
		{RoleOperator, PermRead, true},
	}
	for _, testCase := range cases {
		if got := testCase.role.Can(testCase.perm); got != testCase.allowed {
			t.Fatalf("%s can %s = %t, want %t", testCase.role, testCase.perm, got, testCase.allowed)
		}
	}

	h := newHarness(t)
	owner, ownerPrincipal := h.bootstrap(t, "owner@omnibot.example")
	if _, err := h.service.CreateUser(owner.ID, "operator@omnibot.example", "Operator", "another strong password", false); err != nil {
		t.Fatalf("create user: %v", err)
	}
	_, operatorToken, err := h.service.Login("operator@omnibot.example", "another strong password", "test")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	operator, err := h.service.Authenticate(operatorToken)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	inviteToken := mustInvite(t, h, ownerPrincipal, "default", "operator@omnibot.example", RoleOperator)
	if _, err := h.service.AcceptInvitation(operator, inviteToken); err != nil {
		t.Fatalf("accept: %v", err)
	}
	operator, err = h.service.Authenticate(operatorToken)
	if err != nil {
		t.Fatalf("re-authenticate: %v", err)
	}
	if operator.Can("default", PermWrite) {
		t.Fatal("an operator was allowed to edit records")
	}
	if !operator.Can("default", PermSend) {
		t.Fatal("an operator could not send")
	}
	if operator.Can("other-workspace", PermRead) {
		t.Fatal("membership leaked into another workspace")
	}
	if _, _, err := h.service.Invite(operator, "default", "x@y.example", RoleAnalyst); !errors.Is(err, ErrForbidden) {
		t.Fatalf("operator invite: err = %v, want forbidden", err)
	}
}

func mustInvite(t *testing.T, h *harness, actor Principal, workspace, email string, role Role) string {
	t.Helper()
	_, token, err := h.service.Invite(actor, workspace, email, role)
	if err != nil {
		t.Fatalf("invite: %v", err)
	}
	return token
}

func TestLastOwnerCannotBeRemovedOrDemoted(t *testing.T) {
	h := newHarness(t)
	owner, ownerPrincipal := h.bootstrap(t, "owner@omnibot.example")
	if err := h.service.SetRole(ownerPrincipal, "default", owner.ID, RoleManager); !errors.Is(err, ErrConflict) {
		t.Fatalf("demote last owner: err = %v, want conflict", err)
	}
	if err := h.service.RemoveMember(ownerPrincipal, "default", owner.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("remove last owner: err = %v, want conflict", err)
	}
	if err := h.service.SetRole(ownerPrincipal, "default", owner.ID, RoleOwner); err != nil {
		t.Fatalf("keep owner: %v", err)
	}
}

func TestIdentityStoreIsEncryptedAndReloads(t *testing.T) {
	h := newHarness(t)
	_, principal := h.bootstrap(t, "owner@omniverse.example")
	if _, _, err := h.service.Invite(principal, "default", "invited@omniverse.example", RoleAnalyst); err != nil {
		t.Fatalf("invite: %v", err)
	}
	raw, err := os.ReadFile(h.path)
	if err != nil {
		t.Fatalf("read identity store: %v", err)
	}
	for _, secret := range []string{"owner@omniverse.example", "invited@omniverse.example", "pbkdf2-sha256", "Owner owner"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("plaintext %q found in the identity store", secret)
		}
	}
	info, err := os.Stat(h.path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("identity store mode = %v, want 0600", info.Mode().Perm())
	}

	reopened, err := NewService(h.path, h.key, Options{Now: func() time.Time { return *h.clock }, PBKDF2Iterations: 1000})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if _, _, err := reopened.Login("owner@omniverse.example", "correct horse battery", "test"); err != nil {
		t.Fatalf("login after reopen: %v", err)
	}
	if _, err := NewService(h.path, bytes.Repeat([]byte{1}, 32), Options{}); err == nil {
		t.Fatal("a wrong master key opened the identity store")
	}
}

func TestFingerprintHelpersRejectMalformedHashes(t *testing.T) {
	hash, err := hashPassword("a very long password", 1000)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !strings.HasPrefix(hash, "pbkdf2-sha256$1000$") {
		t.Fatalf("unexpected hash format %q", hash)
	}
	if !verifyPassword("a very long password", hash) {
		t.Fatal("correct password rejected")
	}
	if verifyPassword("a very long passworD", hash) {
		t.Fatal("incorrect password accepted")
	}
	for _, broken := range []string{"", "pbkdf2-sha256$abc$x$y", "md5$1$a$b", "pbkdf2-sha256$1000$$"} {
		if verifyPassword("a very long password", broken) {
			t.Fatalf("malformed record %q verified", broken)
		}
	}
}
