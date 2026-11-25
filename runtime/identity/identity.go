// Package identity implements ISI's enterprise identity and trust layer:
// users, password authentication, revocable sessions, workspace memberships,
// role-based permissions and invitations.
//
// It is deliberately separate from the partnership module. Identity decides who
// may call the business modules; it never stores contacts, drafts or provider
// tokens, and the business modules never store passwords or session tokens.
package identity

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Error kinds. Callers map these onto HTTP status codes.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnauthorized       = errors.New("authentication required")
	ErrForbidden          = errors.New("permission denied")
	ErrNotFound           = errors.New("not found")
	ErrConflict           = errors.New("conflict")
	ErrLocked             = errors.New("too many failed attempts")
)

// Permission is one operation a role may perform in a workspace.
type Permission string

const (
	PermRead    Permission = "read"
	PermWrite   Permission = "write"
	PermSend    Permission = "send"
	PermMembers Permission = "members"
	PermAdmin   Permission = "admin"
)

// Role is a workspace-scoped role.
type Role string

const (
	RoleOwner    Role = "owner"
	RoleAdmin    Role = "admin"
	RoleManager  Role = "manager"
	RoleAnalyst  Role = "analyst"
	RoleOperator Role = "operator"
)

// Roles lists every supported role.
var Roles = []Role{RoleOwner, RoleAdmin, RoleManager, RoleAnalyst, RoleOperator}

// Valid reports whether r is a documented role.
func (r Role) Valid() bool {
	for _, known := range Roles {
		if r == known {
			return true
		}
	}
	return false
}

// Can reports whether the role grants a permission.
//
//	owner    everything, including removing the workspace
//	admin    everything inside the workspace, including members and credentials
//	manager  read, write, send
//	analyst  read and write, never send
//	operator read and send, never edit records or credentials
func (r Role) Can(permission Permission) bool {
	switch r {
	case RoleOwner:
		return true
	case RoleAdmin:
		return permission != "delete"
	case RoleManager:
		return permission == PermRead || permission == PermWrite || permission == PermSend
	case RoleAnalyst:
		return permission == PermRead || permission == PermWrite
	case RoleOperator:
		return permission == PermRead || permission == PermSend
	default:
		return false
	}
}

// Permissions lists what a role may do, for the console.
func (r Role) Permissions() []Permission {
	out := []Permission{}
	for _, permission := range []Permission{PermRead, PermWrite, PermSend, PermMembers, PermAdmin, "delete"} {
		if r.Can(permission) {
			out = append(out, permission)
		}
	}
	return out
}

// User is one person. PasswordHash is a PBKDF2-HMAC-SHA256 record; the password
// itself is never stored.
type User struct {
	ID           string     `json:"id"`
	Email        string     `json:"email"`
	Name         string     `json:"name"`
	IsOwner      bool       `json:"is_owner"`
	Disabled     bool       `json:"disabled"`
	CreatedAt    time.Time  `json:"created_at"`
	LastLoginAt  *time.Time `json:"last_login_at,omitempty"`
	PasswordHash string     `json:"password_hash,omitempty"`
}

// Public strips the password hash for API responses.
func (u User) Public() UserView {
	return UserView{
		ID:          u.ID,
		Email:       u.Email,
		Name:        u.Name,
		IsOwner:     u.IsOwner,
		Disabled:    u.Disabled,
		CreatedAt:   u.CreatedAt,
		LastLoginAt: u.LastLoginAt,
	}
}

// UserView is the safe user representation.
type UserView struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	IsOwner     bool       `json:"is_owner"`
	Disabled    bool       `json:"disabled"`
	CreatedAt   time.Time  `json:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
}

// Session is a revocable bearer session. Only the SHA-256 of the token is
// stored, so the store is useless for impersonation if read.
type Session struct {
	ID        string     `json:"id"`
	UserID    string     `json:"user_id"`
	TokenHash string     `json:"token_hash"`
	Label     string     `json:"label,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

// SessionView is the safe session representation.
type SessionView struct {
	ID        string     `json:"id"`
	UserID    string     `json:"user_id"`
	Label     string     `json:"label,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	Expired   bool       `json:"expired"`
	Current   bool       `json:"current,omitempty"`
}

// Membership grants one user one role in one workspace.
type Membership struct {
	UserID      string    `json:"user_id"`
	WorkspaceID string    `json:"workspace_id"`
	Role        Role      `json:"role"`
	InvitedBy   string    `json:"invited_by,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// MemberView joins a membership with its user for the console.
type MemberView struct {
	UserID      string       `json:"user_id"`
	Email       string       `json:"email"`
	Name        string       `json:"name"`
	Role        Role         `json:"role"`
	CreatedAt   time.Time    `json:"created_at"`
	Permissions []Permission `json:"permissions,omitempty"`
}

// Invitation is a single-use workspace invitation bound to an email address.
type Invitation struct {
	ID          string     `json:"id"`
	WorkspaceID string     `json:"workspace_id"`
	Email       string     `json:"email"`
	Role        Role       `json:"role"`
	TokenHash   string     `json:"token_hash"`
	CreatedBy   string     `json:"created_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	AcceptedAt  *time.Time `json:"accepted_at,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
}

// InvitationView is the safe invitation representation.
type InvitationView struct {
	ID          string     `json:"id"`
	WorkspaceID string     `json:"workspace_id"`
	Email       string     `json:"email"`
	Role        Role       `json:"role"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	AcceptedAt  *time.Time `json:"accepted_at,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	Expired     bool       `json:"expired"`
}

// AuditEntry is one append-only identity event.
type AuditEntry struct {
	ID         string    `json:"id"`
	At         time.Time `json:"at"`
	ActorID    string    `json:"actor_id,omitempty"`
	ActorEmail string    `json:"actor_email,omitempty"`
	Action     string    `json:"action"`
	Subject    string    `json:"subject"`
	Detail     string    `json:"detail,omitempty"`
}

// Principal is the authenticated caller.
type Principal struct {
	User        *User
	SessionID   string
	Memberships map[string]Role
	// Legacy marks the shared connector token. It keeps the existing console
	// working; it is not a user and is audited as such.
	Legacy bool
}

// RoleFor returns the role a principal holds in a workspace, or "".
func (p Principal) RoleFor(workspaceID string) Role {
	if p.Legacy {
		return RoleOwner
	}
	return p.Memberships[workspaceID]
}

// Can reports whether the principal may perform an operation in a workspace.
func (p Principal) Can(workspaceID string, permission Permission) bool {
	role := p.RoleFor(workspaceID)
	if role == "" {
		return false
	}
	return role.Can(permission)
}

type state struct {
	Version     int          `json:"version"`
	Users       []User       `json:"users"`
	Sessions    []Session    `json:"sessions"`
	Memberships []Membership `json:"memberships"`
	Invitations []Invitation `json:"invitations"`
	Audit       []AuditEntry `json:"audit"`
}

// Options configures the identity service.
type Options struct {
	Now        func() time.Time
	SessionTTL time.Duration
	// PBKDF2Iterations defaults to 120000. Tests may lower it.
	PBKDF2Iterations int
}

// Service owns identity records in one encrypted file.
type Service struct {
	mu         sync.Mutex
	path       string
	aead       cipher.AEAD
	now        func() time.Time
	sessionTTL time.Duration
	iterations int
	failures   map[string]failureState
}

type failureState struct {
	count     int
	lockUntil time.Time
}

const identityAAD = "cos-isi-identity-store-v1"

type envelope struct {
	Version int    `json:"version"`
	Cipher  string `json:"cipher"`
	Data    string `json:"data"`
}

var emailPattern = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)

// NewService opens (or creates) the encrypted identity store.
func NewService(path string, key []byte, opts Options) (*Service, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("identity store key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create identity directory: %w", err)
		}
	}
	service := &Service{
		path:       path,
		aead:       aead,
		now:        opts.Now,
		sessionTTL: opts.SessionTTL,
		iterations: opts.PBKDF2Iterations,
		failures:   map[string]failureState{},
	}
	if service.now == nil {
		service.now = func() time.Time { return time.Now().UTC() }
	}
	if service.sessionTTL <= 0 {
		service.sessionTTL = 12 * time.Hour
	}
	if service.iterations <= 0 {
		service.iterations = 120_000
	}
	if _, err := service.load(); err != nil {
		return nil, err
	}
	return service, nil
}

func emptyState() *state { return &state{Version: 1} }

func (s *Service) load() (*state, error) {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return emptyState(), nil
	}
	if err != nil {
		return nil, err
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("identity store is not valid JSON: %w", err)
	}
	if env.Cipher != "aes-256-gcm" {
		return nil, fmt.Errorf("unsupported identity store cipher %q", env.Cipher)
	}
	blob, err := base64.StdEncoding.DecodeString(env.Data)
	if err != nil {
		return nil, err
	}
	if len(blob) < 12 {
		return nil, errors.New("identity store is truncated")
	}
	plain, err := s.aead.Open(nil, blob[:12], blob[12:], []byte(identityAAD))
	if err != nil {
		return nil, errors.New("identity store could not be decrypted (wrong master key or corrupt file)")
	}
	out := emptyState()
	if err := json.Unmarshal(plain, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) save(data *state) error {
	plain, err := json.Marshal(data)
	if err != nil {
		return err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := s.aead.Seal(nil, nonce, plain, []byte(identityAAD))
	env := envelope{Version: 1, Cipher: "aes-256-gcm", Data: base64.StdEncoding.EncodeToString(append(nonce, sealed...))}
	out, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Service) snapshot() (*state, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Service) update(fn func(*state) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.load()
	if err != nil {
		return err
	}
	if err := fn(current); err != nil {
		return err
	}
	return s.save(current)
}

// HasUsers reports whether any account exists yet.
func (s *Service) HasUsers() (bool, error) {
	data, err := s.snapshot()
	if err != nil {
		return false, err
	}
	return len(data.Users) > 0, nil
}

// Bootstrap creates the first owner. It fails once any user exists, so it cannot
// be used to mint a second owner after setup.
func (s *Service) Bootstrap(email, name, password string) (User, error) {
	email, name, err := normalizeIdentity(email, name, password)
	if err != nil {
		return User{}, err
	}
	hash, err := hashPassword(password, s.iterations)
	if err != nil {
		return User{}, err
	}
	now := s.now()
	user := User{
		ID:           newID("usr"),
		Email:        email,
		Name:         name,
		IsOwner:      true,
		CreatedAt:    now,
		PasswordHash: hash,
	}
	err = s.update(func(st *state) error {
		if len(st.Users) > 0 {
			return fmt.Errorf("%w: the installation already has an owner", ErrConflict)
		}
		st.Users = append(st.Users, user)
		st.Memberships = append(st.Memberships, Membership{
			UserID: user.ID, WorkspaceID: "default", Role: RoleOwner, CreatedAt: now,
		})
		appendAudit(st, now, user, "identity.bootstrap", user.ID, "first owner created and granted the default workspace")
		return nil
	})
	if err != nil {
		return User{}, err
	}
	return user, nil
}

func normalizeIdentity(email, name, password string) (string, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !emailPattern.MatchString(email) {
		return "", "", fmt.Errorf("%w: a valid email address is required", ErrInvalidRequest)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", "", fmt.Errorf("%w: a display name is required", ErrInvalidRequest)
	}
	if len(name) > 120 {
		return "", "", fmt.Errorf("%w: name exceeds 120 characters", ErrInvalidRequest)
	}
	if len(password) < 12 {
		return "", "", fmt.Errorf("%w: password must be at least 12 characters", ErrInvalidRequest)
	}
	if len(password) > 200 {
		return "", "", fmt.Errorf("%w: password exceeds 200 characters", ErrInvalidRequest)
	}
	return email, name, nil
}

// CreateUser adds a user. Only an installation owner may do this.
func (s *Service) CreateUser(actorID, email, name, password string, isOwner bool) (User, error) {
	email, name, err := normalizeIdentity(email, name, password)
	if err != nil {
		return User{}, err
	}
	hash, err := hashPassword(password, s.iterations)
	if err != nil {
		return User{}, err
	}
	now := s.now()
	user := User{ID: newID("usr"), Email: email, Name: name, IsOwner: isOwner, CreatedAt: now, PasswordHash: hash}
	err = s.update(func(st *state) error {
		actor, ok := findUser(st, actorID)
		if !ok || !actor.IsOwner || actor.Disabled {
			return fmt.Errorf("%w: only an installation owner may create users", ErrForbidden)
		}
		for _, existing := range st.Users {
			if existing.Email == email {
				return fmt.Errorf("%w: %s already has an account", ErrConflict, email)
			}
		}
		st.Users = append(st.Users, user)
		appendAudit(st, now, actor, "user.created", user.ID, email)
		return nil
	})
	if err != nil {
		return User{}, err
	}
	return user, nil
}

// Login verifies a password and returns a session plus its one-time token.
func (s *Service) Login(email, password, label string) (SessionView, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return SessionView{}, "", fmt.Errorf("%w: email and password are required", ErrInvalidRequest)
	}
	s.mu.Lock()
	if state, ok := s.failures[email]; ok && s.now().Before(state.lockUntil) {
		s.mu.Unlock()
		return SessionView{}, "", fmt.Errorf("%w: retry in %d seconds", ErrLocked, int(time.Until(state.lockUntil).Seconds())+1)
	}
	s.mu.Unlock()

	data, err := s.snapshot()
	if err != nil {
		return SessionView{}, "", err
	}
	var user *User
	for index := range data.Users {
		if data.Users[index].Email == email {
			user = &data.Users[index]
			break
		}
	}
	// Hash even when the account is unknown so timing does not reveal existence.
	hash := dummyHash(s.iterations)
	if user != nil {
		hash = user.PasswordHash
	}
	valid := verifyPassword(password, hash)
	if user == nil || !valid || user.Disabled {
		s.recordFailure(email)
		return SessionView{}, "", fmt.Errorf("%w: email or password is incorrect", ErrInvalidCredentials)
	}
	s.clearFailures(email)

	token, err := randomToken(sessionTokenPrefix)
	if err != nil {
		return SessionView{}, "", err
	}
	now := s.now()
	session := Session{
		ID:        newID("ses"),
		UserID:    user.ID,
		TokenHash: hashToken(token),
		Label:     truncate(strings.TrimSpace(label), 120),
		CreatedAt: now,
		ExpiresAt: now.Add(s.sessionTTL),
	}
	err = s.update(func(st *state) error {
		st.Sessions = append(st.Sessions, session)
		for index := range st.Users {
			if st.Users[index].ID == user.ID {
				login := now
				st.Users[index].LastLoginAt = &login
			}
		}
		appendAudit(st, now, *user, "session.created", session.ID, "login from "+firstNonEmpty(session.Label, "unnamed client"))
		return nil
	})
	if err != nil {
		return SessionView{}, "", err
	}
	return SessionView{
		ID:        session.ID,
		UserID:    session.UserID,
		Label:     session.Label,
		CreatedAt: session.CreatedAt,
		ExpiresAt: session.ExpiresAt,
	}, token, nil
}

func (s *Service) recordFailure(email string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.failures[email]
	state.count++
	if state.count >= 5 {
		state.lockUntil = s.now().Add(5 * time.Minute)
		state.count = 0
	}
	s.failures[email] = state
}

func (s *Service) clearFailures(email string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failures, email)
}

// Authenticate resolves a session token to a principal.
func (s *Service) Authenticate(token string) (Principal, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Principal{}, ErrUnauthorized
	}
	data, err := s.snapshot()
	if err != nil {
		return Principal{}, err
	}
	want := hashToken(token)
	now := s.now()
	for _, session := range data.Sessions {
		if subtle.ConstantTimeCompare([]byte(session.TokenHash), []byte(want)) != 1 {
			continue
		}
		if session.RevokedAt != nil {
			return Principal{}, fmt.Errorf("%w: session was revoked", ErrUnauthorized)
		}
		if !session.ExpiresAt.After(now) {
			return Principal{}, fmt.Errorf("%w: session expired", ErrUnauthorized)
		}
		var user *User
		for index := range data.Users {
			if data.Users[index].ID == session.UserID {
				user = &data.Users[index]
				break
			}
		}
		if user == nil || user.Disabled {
			return Principal{}, fmt.Errorf("%w: account is not active", ErrUnauthorized)
		}
		principal := Principal{User: user, SessionID: session.ID, Memberships: map[string]Role{}}
		for _, membership := range data.Memberships {
			if membership.UserID == user.ID {
				principal.Memberships[membership.WorkspaceID] = membership.Role
			}
		}
		return principal, nil
	}
	return Principal{}, fmt.Errorf("%w: unknown session", ErrUnauthorized)
}

// Logout revokes the presented session.
func (s *Service) Logout(token string) error {
	want := hashToken(strings.TrimSpace(token))
	now := s.now()
	return s.update(func(st *state) error {
		for index := range st.Sessions {
			if st.Sessions[index].TokenHash != want {
				continue
			}
			if st.Sessions[index].RevokedAt == nil {
				revoked := now
				st.Sessions[index].RevokedAt = &revoked
				appendAudit(st, now, User{Email: "session:" + st.Sessions[index].ID}, "session.revoked", st.Sessions[index].ID, "logout")
			}
			return nil
		}
		return fmt.Errorf("%w: unknown session", ErrNotFound)
	})
}

// Sessions lists the caller's sessions without token material.
func (s *Service) Sessions(userID, currentID string) ([]SessionView, error) {
	data, err := s.snapshot()
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := []SessionView{}
	for _, session := range data.Sessions {
		if session.UserID != userID {
			continue
		}
		out = append(out, SessionView{
			ID:        session.ID,
			UserID:    session.UserID,
			Label:     session.Label,
			CreatedAt: session.CreatedAt,
			ExpiresAt: session.ExpiresAt,
			RevokedAt: session.RevokedAt,
			Expired:   !session.ExpiresAt.After(now),
			Current:   session.ID == currentID,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// RevokeSession revokes one session. Users may revoke their own; owners any.
func (s *Service) RevokeSession(actor Principal, sessionID string) error {
	now := s.now()
	return s.update(func(st *state) error {
		for index := range st.Sessions {
			if st.Sessions[index].ID != sessionID {
				continue
			}
			if actor.User == nil {
				return fmt.Errorf("%w: a user session is required", ErrForbidden)
			}
			if st.Sessions[index].UserID != actor.User.ID && !actor.User.IsOwner {
				return fmt.Errorf("%w: you may only revoke your own sessions", ErrForbidden)
			}
			if st.Sessions[index].RevokedAt == nil {
				revoked := now
				st.Sessions[index].RevokedAt = &revoked
				appendAudit(st, now, *actor.User, "session.revoked", sessionID, "revoked by "+actor.User.Email)
			}
			return nil
		}
		return fmt.Errorf("%w: session %q", ErrNotFound, sessionID)
	})
}

// Invite creates a single-use invitation. The caller must hold the members
// permission in the workspace.
func (s *Service) Invite(actor Principal, workspaceID, email string, role Role) (InvitationView, string, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return InvitationView{}, "", fmt.Errorf("%w: workspace is required", ErrInvalidRequest)
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if !emailPattern.MatchString(email) {
		return InvitationView{}, "", fmt.Errorf("%w: a valid email address is required", ErrInvalidRequest)
	}
	if role == "" {
		role = RoleAnalyst
	}
	if !role.Valid() {
		return InvitationView{}, "", fmt.Errorf("%w: unknown role %q", ErrInvalidRequest, role)
	}
	if !actor.Can(workspaceID, PermMembers) {
		return InvitationView{}, "", fmt.Errorf("%w: you cannot invite members to this workspace", ErrForbidden)
	}
	if actor.Legacy && role == RoleOwner {
		// Allowed, but it must be an explicit act by a real user.
		return InvitationView{}, "", fmt.Errorf("%w: the shared connector token cannot mint workspace owners", ErrForbidden)
	}
	token, err := randomToken(invitationTokenPrefix)
	if err != nil {
		return InvitationView{}, "", err
	}
	now := s.now()
	invitation := Invitation{
		ID:          newID("inv"),
		WorkspaceID: workspaceID,
		Email:       email,
		Role:        role,
		TokenHash:   hashToken(token),
		CreatedBy:   principalID(actor),
		CreatedAt:   now,
		ExpiresAt:   now.Add(7 * 24 * time.Hour),
	}
	err = s.update(func(st *state) error {
		for _, membership := range st.Memberships {
			if membership.WorkspaceID != workspaceID {
				continue
			}
			for _, user := range st.Users {
				if user.ID == membership.UserID && user.Email == email {
					return fmt.Errorf("%w: %s is already a member", ErrConflict, email)
				}
			}
		}
		st.Invitations = append(st.Invitations, invitation)
		appendAudit(st, now, actorUser(actor), "invitation.created", invitation.ID, email+" as "+string(role)+" in "+workspaceID)
		return nil
	})
	if err != nil {
		return InvitationView{}, "", err
	}
	return invitation.view(now), token, nil
}

func (i Invitation) view(now time.Time) InvitationView {
	return InvitationView{
		ID: i.ID, WorkspaceID: i.WorkspaceID, Email: i.Email, Role: i.Role,
		CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt, AcceptedAt: i.AcceptedAt,
		RevokedAt: i.RevokedAt, Expired: !i.ExpiresAt.After(now),
	}
}

// AcceptInvitation redeems a token for the signed-in user whose email matches.
func (s *Service) AcceptInvitation(actor Principal, token string) (Membership, error) {
	if actor.User == nil {
		return Membership{}, fmt.Errorf("%w: sign in with the invited address first", ErrUnauthorized)
	}
	want := hashToken(strings.TrimSpace(token))
	now := s.now()
	var accepted Membership
	err := s.update(func(st *state) error {
		for index := range st.Invitations {
			invitation := &st.Invitations[index]
			if invitation.TokenHash != want {
				continue
			}
			switch {
			case invitation.RevokedAt != nil:
				return fmt.Errorf("%w: invitation was revoked", ErrConflict)
			case invitation.AcceptedAt != nil:
				return fmt.Errorf("%w: invitation was already used", ErrConflict)
			case !invitation.ExpiresAt.After(now):
				return fmt.Errorf("%w: invitation expired", ErrConflict)
			case invitation.Email != actor.User.Email:
				return fmt.Errorf("%w: this invitation is for %s", ErrForbidden, invitation.Email)
			}
			for _, membership := range st.Memberships {
				if membership.UserID == actor.User.ID && membership.WorkspaceID == invitation.WorkspaceID {
					return fmt.Errorf("%w: you are already a member", ErrConflict)
				}
			}
			accepted = Membership{
				UserID:      actor.User.ID,
				WorkspaceID: invitation.WorkspaceID,
				Role:        invitation.Role,
				InvitedBy:   invitation.CreatedBy,
				CreatedAt:   now,
			}
			st.Memberships = append(st.Memberships, accepted)
			acceptedAt := now
			invitation.AcceptedAt = &acceptedAt
			appendAudit(st, now, *actor.User, "invitation.accepted", invitation.ID, actor.User.Email+" joined "+invitation.WorkspaceID+" as "+string(invitation.Role))
			return nil
		}
		return fmt.Errorf("%w: invitation token", ErrNotFound)
	})
	if err != nil {
		return Membership{}, err
	}
	return accepted, nil
}

// Members lists workspace members.
func (s *Service) Members(actor Principal, workspaceID string) ([]MemberView, error) {
	if !actor.Can(workspaceID, PermRead) {
		return nil, fmt.Errorf("%w: you cannot read this workspace", ErrForbidden)
	}
	data, err := s.snapshot()
	if err != nil {
		return nil, err
	}
	byID := map[string]User{}
	for _, user := range data.Users {
		byID[user.ID] = user
	}
	out := []MemberView{}
	for _, membership := range data.Memberships {
		if membership.WorkspaceID != workspaceID {
			continue
		}
		user := byID[membership.UserID]
		out = append(out, MemberView{
			UserID: user.ID, Email: user.Email, Name: user.Name, Role: membership.Role,
			CreatedAt: membership.CreatedAt, Permissions: membership.Role.Permissions(),
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Email < out[j].Email })
	return out, nil
}

// SetRole changes a member's role.
func (s *Service) SetRole(actor Principal, workspaceID, userID string, role Role) error {
	if !role.Valid() {
		return fmt.Errorf("%w: unknown role %q", ErrInvalidRequest, role)
	}
	if !actor.Can(workspaceID, PermMembers) {
		return fmt.Errorf("%w: you cannot change members of this workspace", ErrForbidden)
	}
	now := s.now()
	return s.update(func(st *state) error {
		owners := 0
		targetIndex := -1
		for index, membership := range st.Memberships {
			if membership.WorkspaceID != workspaceID {
				continue
			}
			if membership.Role == RoleOwner {
				owners++
			}
			if membership.UserID == userID {
				targetIndex = index
			}
		}
		if targetIndex < 0 {
			return fmt.Errorf("%w: member %q", ErrNotFound, userID)
		}
		if st.Memberships[targetIndex].Role == RoleOwner && role != RoleOwner && owners <= 1 {
			return fmt.Errorf("%w: the last workspace owner cannot be demoted", ErrConflict)
		}
		st.Memberships[targetIndex].Role = role
		appendAudit(st, now, actorUser(actor), "membership.role_changed", userID, workspaceID+" set to "+string(role))
		return nil
	})
}

// RemoveMember removes a membership, refusing to strand a workspace without an
// owner.
func (s *Service) RemoveMember(actor Principal, workspaceID, userID string) error {
	if !actor.Can(workspaceID, PermMembers) {
		return fmt.Errorf("%w: you cannot remove members from this workspace", ErrForbidden)
	}
	now := s.now()
	return s.update(func(st *state) error {
		owners := 0
		targetRole := Role("")
		for _, membership := range st.Memberships {
			if membership.WorkspaceID != workspaceID {
				continue
			}
			if membership.Role == RoleOwner {
				owners++
			}
			if membership.UserID == userID {
				targetRole = membership.Role
			}
		}
		if targetRole == "" {
			return fmt.Errorf("%w: member %q", ErrNotFound, userID)
		}
		if targetRole == RoleOwner && owners <= 1 {
			return fmt.Errorf("%w: the last workspace owner cannot be removed", ErrConflict)
		}
		kept := st.Memberships[:0]
		for _, membership := range st.Memberships {
			if membership.WorkspaceID == workspaceID && membership.UserID == userID {
				continue
			}
			kept = append(kept, membership)
		}
		st.Memberships = kept
		appendAudit(st, now, actorUser(actor), "membership.removed", userID, workspaceID)
		return nil
	})
}

// Invitations lists workspace invitations.
func (s *Service) Invitations(actor Principal, workspaceID string) ([]InvitationView, error) {
	if !actor.Can(workspaceID, PermMembers) {
		return nil, fmt.Errorf("%w: you cannot read invitations for this workspace", ErrForbidden)
	}
	data, err := s.snapshot()
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := []InvitationView{}
	for _, invitation := range data.Invitations {
		if invitation.WorkspaceID == workspaceID {
			out = append(out, invitation.view(now))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// Users lists accounts for an installation owner.
func (s *Service) Users(actor Principal) ([]UserView, error) {
	if actor.User == nil || !actor.User.IsOwner {
		return nil, fmt.Errorf("%w: only an installation owner may list users", ErrForbidden)
	}
	data, err := s.snapshot()
	if err != nil {
		return nil, err
	}
	out := []UserView{}
	for _, user := range data.Users {
		out = append(out, user.Public())
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Email < out[j].Email })
	return out, nil
}

// Audit returns the identity trail, newest first.
func (s *Service) Audit(actor Principal) ([]AuditEntry, error) {
	if actor.User == nil || !actor.User.IsOwner {
		return nil, fmt.Errorf("%w: only an installation owner may read the identity audit", ErrForbidden)
	}
	data, err := s.snapshot()
	if err != nil {
		return nil, err
	}
	out := append([]AuditEntry(nil), data.Audit...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

// GrantMembership adds a membership directly. It is used when a user creates a
// workspace and must become its owner; the caller is checked like any other
// membership change.
func (s *Service) GrantMembership(actor Principal, workspaceID, userID string, role Role) error {
	if !role.Valid() {
		return fmt.Errorf("%w: unknown role %q", ErrInvalidRequest, role)
	}
	if actor.User == nil {
		return fmt.Errorf("%w: a user session is required to grant a membership", ErrForbidden)
	}
	if !actor.User.IsOwner && !actor.Can(workspaceID, PermMembers) {
		return fmt.Errorf("%w: you cannot grant memberships in this workspace", ErrForbidden)
	}
	now := s.now()
	return s.update(func(st *state) error {
		if _, ok := findUser(st, userID); !ok {
			return fmt.Errorf("%w: user %q", ErrNotFound, userID)
		}
		for index := range st.Memberships {
			if st.Memberships[index].WorkspaceID == workspaceID && st.Memberships[index].UserID == userID {
				st.Memberships[index].Role = role
				appendAudit(st, now, actorUser(actor), "membership.role_changed", userID, workspaceID+" set to "+string(role))
				return nil
			}
		}
		st.Memberships = append(st.Memberships, Membership{
			UserID: userID, WorkspaceID: workspaceID, Role: role, InvitedBy: actor.User.ID, CreatedAt: now,
		})
		appendAudit(st, now, actorUser(actor), "membership.granted", userID, workspaceID+" as "+string(role))
		return nil
	})
}

// Stats is a read-only inventory of the identity store, used by the preservation
// tooling to prove accounts survived an upgrade.
type Stats struct {
	Users          int `json:"users"`
	ActiveUsers    int `json:"active_users"`
	Sessions       int `json:"sessions"`
	ActiveSessions int `json:"active_sessions"`
	Memberships    int `json:"memberships"`
	Invitations    int `json:"invitations"`
	AuditEntries   int `json:"audit_entries"`
}

// Stats counts identity records without exposing them.
func (s *Service) Stats() (Stats, error) {
	data, err := s.snapshot()
	if err != nil {
		return Stats{}, err
	}
	now := s.now()
	stats := Stats{
		Users:        len(data.Users),
		Sessions:     len(data.Sessions),
		Memberships:  len(data.Memberships),
		Invitations:  len(data.Invitations),
		AuditEntries: len(data.Audit),
	}
	for _, user := range data.Users {
		if !user.Disabled {
			stats.ActiveUsers++
		}
	}
	for _, session := range data.Sessions {
		if session.RevokedAt == nil && session.ExpiresAt.After(now) {
			stats.ActiveSessions++
		}
	}
	return stats, nil
}

// WorkspacesFor lists the workspaces a principal may read.
func (s *Service) WorkspacesFor(actor Principal) (map[string]Role, error) {
	if actor.Legacy {
		return nil, nil // the caller falls back to the registry list
	}
	out := map[string]Role{}
	for workspaceID, role := range actor.Memberships {
		out[workspaceID] = role
	}
	return out, nil
}

func actorUser(p Principal) User {
	if p.User != nil {
		return *p.User
	}
	return User{Email: "connector-token"}
}

func principalID(p Principal) string {
	if p.User != nil {
		return p.User.ID
	}
	return "connector-token"
}

func findUser(st *state, id string) (User, bool) {
	for _, user := range st.Users {
		if user.ID == id {
			return user, true
		}
	}
	return User{}, false
}

func appendAudit(st *state, at time.Time, actor User, action, subject, detail string) {
	st.Audit = append(st.Audit, AuditEntry{
		ID:         newID("iaud"),
		At:         at,
		ActorID:    actor.ID,
		ActorEmail: actor.Email,
		Action:     action,
		Subject:    subject,
		Detail:     truncate(detail, 400),
	})
}

// --- password and token primitives ---

func hashPassword(password string, iterations int) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := pbkdf2SHA256([]byte(password), salt, iterations, 32)
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", iterations, base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

func verifyPassword(password, record string) bool {
	parts := strings.Split(record, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	var iterations int
	if _, err := fmt.Sscanf(parts[1], "%d", &iterations); err != nil || iterations <= 0 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	// An empty salt or digest would make the comparison vacuously true.
	if len(salt) < 8 || len(want) < 16 {
		return false
	}
	got := pbkdf2SHA256([]byte(password), salt, iterations, len(want))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash is a fixed record used to keep login timing uniform for unknown
// accounts. It never matches a real password.
func dummyHash(iterations int) string {
	key := pbkdf2SHA256([]byte("not-a-real-password"), []byte("dummy-salt-16byt"), iterations, 32)
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", iterations,
		base64.RawStdEncoding.EncodeToString([]byte("dummy-salt-16byt")),
		base64.RawStdEncoding.EncodeToString(key))
}

// pbkdf2SHA256 implements PBKDF2-HMAC-SHA256 (RFC 8018) with the standard
// library only, so the module has no external crypto dependency.
func pbkdf2SHA256(password, salt []byte, iterations, keyLen int) []byte {
	prf := hmac.New(sha256.New, password)
	hashLen := prf.Size()
	blocks := (keyLen + hashLen - 1) / hashLen
	out := make([]byte, 0, blocks*hashLen)
	for block := 1; block <= blocks; block++ {
		prf.Reset()
		prf.Write(salt)
		prf.Write([]byte{byte(block >> 24), byte(block >> 16), byte(block >> 8), byte(block)})
		u := prf.Sum(nil)
		t := append([]byte(nil), u...)
		for n := 2; n <= iterations; n++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(nil)
			for i := range t {
				t[i] ^= u[i]
			}
		}
		out = append(out, t...)
	}
	return out[:keyLen]
}

// Token prefixes keep credential types distinguishable, so a request can never
// be mistaken for a different kind of credential. Only the SHA-256 is stored.
const (
	sessionTokenPrefix    = "isi_ses_"
	invitationTokenPrefix = "isi_inv_"
)

func randomToken(prefix string) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(buf), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newID(prefix string) string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return prefix + "_" + hex.EncodeToString([]byte(time.Now().UTC().Format(time.RFC3339Nano)))[:16]
	}
	return prefix + "_" + hex.EncodeToString(buf)
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return strings.TrimSpace(value[:max]) + "…"
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
