// Package toolfabric is Omnibot Buddy's execution and integration layer. It sits
// beneath the assistant: the intelligence engine plans, and the fabric is the
// only place a request can reach an external service.
//
// Safety model:
//   - connectors are workspace-scoped and store secrets encrypted at rest;
//   - every connector declares the scopes it supports, and every action maps to
//     one declared scope and one class (read, prepare, write, destructive);
//   - read actions may run immediately, but write/send/delete/execute actions
//     require an explicit human approval before execution;
//   - every attempt produces an append-only receipt with actor, connector,
//     approval, status, duration and safe evidence - never the secret or body;
//   - timeouts, idempotency, rate limits and circuit breakers bound the damage.
//
// The fabric does not reason and does not answer questions. It executes.
package toolfabric

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Error kinds mapped onto HTTP status codes by the connector.
var (
	ErrInvalidRequest    = errors.New("invalid tool fabric request")
	ErrNotFound          = errors.New("tool fabric record not found")
	ErrScopeMissing      = errors.New("connector does not declare the required scope")
	ErrCredentialMissing = errors.New("connector credential is missing or revoked")
	ErrApprovalRequired  = errors.New("this action requires explicit approval")
	ErrApprovalExpired   = errors.New("approval has expired")
	ErrActionNotApproved = errors.New("action is not approved")
	ErrRateLimited       = errors.New("connector rate limit reached")
	ErrCircuitOpen       = errors.New("connector circuit breaker is open after repeated failures")
	ErrBlocked           = errors.New("request blocked by connector safety policy")
)

const (
	KindGitHub = "github"
	KindHTTP   = "http"

	ScopeRead    = "read"
	ScopeWrite   = "write"
	ScopeSend    = "send"
	ScopeDelete  = "delete"
	ScopeExecute = "execute"

	ClassRead        = "read"
	ClassPrepare     = "prepare"
	ClassWrite       = "write"
	ClassDestructive = "destructive"

	AuthNone   = "none"
	AuthBearer = "bearer"
	AuthAPIKey = "apikey"

	StateReady            = "ready"
	StateNeedsCredentials = "needs_credentials"
	StateUnverified       = "unverified"
	StateRevoked          = "revoked"

	StatusPending  = "pending_approval"
	StatusApproved = "approved"
	StatusExecuted = "executed"
	StatusFailed   = "failed"
	StatusRejected = "rejected"
	StatusExpired  = "expired"

	OutcomeOK      = "ok"
	OutcomeError   = "error"
	OutcomeBlocked = "blocked"

	FormatConnector = "omnibot-connector/v1"
	FormatStore     = "omnibot-toolfabric-store/v1"
)

// Connector is one authenticated (or public) integration in one workspace.
type Connector struct {
	Format        string            `json:"format"`
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Kind          string            `json:"kind"`
	BaseURL       string            `json:"base_url,omitempty"`
	AuthType      string            `json:"auth_type"`
	AuthHeader    string            `json:"auth_header,omitempty"`
	Scopes        []string          `json:"scopes"`
	Config        map[string]string `json:"config,omitempty"`
	State         string            `json:"state"`
	CreatedBy     string            `json:"created_by,omitempty"`
	CreatedAt     time.Time         `json:"created_at"`
	LastCheckedAt *time.Time        `json:"last_checked_at,omitempty"`
	LastError     string            `json:"last_error,omitempty"`
	HasCredential bool              `json:"has_credential"`
}

// ActionSpec is one capability an adapter exposes.
type ActionSpec struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Class       string   `json:"class"`
	Scope       string   `json:"scope"`
	Params      []string `json:"params"`
	Sensitive   bool     `json:"sensitive"`
	Idempotent  bool     `json:"idempotent"`
}

// Action is a requested execution. Sensitive actions live here while they wait
// for approval, so the request and the approval are both auditable.
type Action struct {
	ID                string            `json:"id"`
	ConnectorID       string            `json:"connector_id"`
	Name              string            `json:"action"`
	Class             string            `json:"class"`
	Params            map[string]string `json:"params,omitempty"`
	Status            string            `json:"status"`
	IdempotencyKey    string            `json:"idempotency_key,omitempty"`
	RequestedBy       string            `json:"requested_by,omitempty"`
	ApprovedBy        string            `json:"approved_by,omitempty"`
	SelfApproved      bool              `json:"self_approved,omitempty"`
	CreatedAt         time.Time         `json:"created_at"`
	ApprovedAt        *time.Time        `json:"approved_at,omitempty"`
	ApprovalExpiresAt *time.Time        `json:"approval_expires_at,omitempty"`
	ExecutedAt        *time.Time        `json:"executed_at,omitempty"`
	ReceiptID         string            `json:"receipt_id,omitempty"`
	Error             string            `json:"error,omitempty"`
}

// Receipt is the append-only record of one attempt.
type Receipt struct {
	ID          string    `json:"id"`
	ConnectorID string    `json:"connector_id"`
	Action      string    `json:"action"`
	Class       string    `json:"class"`
	Outcome     string    `json:"outcome"`
	HTTPStatus  int       `json:"http_status,omitempty"`
	DurationMS  int64     `json:"duration_ms"`
	RequestedBy string    `json:"requested_by,omitempty"`
	ApprovedBy  string    `json:"approved_by,omitempty"`
	Evidence    []string  `json:"evidence,omitempty"`
	Error       string    `json:"error,omitempty"`
	At          time.Time `json:"at"`
}

// Data is the encrypted document for one workspace.
type Data struct {
	Format      string                 `json:"format"`
	Connectors  []Connector            `json:"connectors"`
	Credentials map[string]string      `json:"credentials,omitempty"`
	Actions     []Action               `json:"actions"`
	Receipts    []Receipt              `json:"receipts"`
	Recent      map[string][]time.Time `json:"recent,omitempty"`
	Failures    map[string]int         `json:"failures,omitempty"`
	OpenUntil   map[string]time.Time   `json:"open_until,omitempty"`
}

// Result is what an adapter returns. Data is a small, safe summary that may be
// shown to the operator and used as evidence; response bodies are not stored.
type Result struct {
	Status   int            `json:"status"`
	Evidence []string       `json:"evidence,omitempty"`
	Data     map[string]any `json:"data,omitempty"`
}

// Adapter is a reusable connector implementation.
type Adapter interface {
	Actions() []ActionSpec
	Do(ctx context.Context, connector Connector, secret string, spec ActionSpec, params map[string]string) (Result, error)
	Test(ctx context.Context, connector Connector, secret string) (Result, error)
}

func adapterFor(kind string, client *http.Client) (Adapter, bool) {
	switch kind {
	case KindGitHub:
		return &githubAdapter{client: client}, true
	case KindHTTP:
		return &httpAdapter{client: client}, true
	default:
		return nil, false
	}
}

func lookupAction(adapter Adapter, name string) (ActionSpec, bool) {
	for _, spec := range adapter.Actions() {
		if spec.Name == name {
			return spec, true
		}
	}
	return ActionSpec{}, false
}

// ---------------- GitHub adapter ----------------

type githubAdapter struct{ client *http.Client }

func (a *githubAdapter) Actions() []ActionSpec {
	return []ActionSpec{
		{Name: "repo.get", Description: "Read a public or accessible repository", Class: ClassRead, Scope: ScopeRead, Params: []string{"owner", "repo"}, Idempotent: true},
		{Name: "issues.list", Description: "List issues in a repository", Class: ClassRead, Scope: ScopeRead, Params: []string{"owner", "repo"}, Idempotent: true},
		{Name: "issue.create", Description: "Create an issue (requires approval)", Class: ClassWrite, Scope: ScopeWrite, Params: []string{"owner", "repo", "title"}, Sensitive: true},
		{Name: "issue.comment", Description: "Comment on an issue (requires approval)", Class: ClassWrite, Scope: ScopeWrite, Params: []string{"owner", "repo", "number", "body"}, Sensitive: true},
	}
}

func (a *githubAdapter) endpoint(connector Connector) string {
	base := strings.TrimSpace(connector.BaseURL)
	if base == "" {
		base = "https://api.github.com"
	}
	return strings.TrimSuffix(base, "/")
}

func (a *githubAdapter) request(ctx context.Context, connector Connector, secret, method, path string, payload any) (Result, error) {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return Result{}, err
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, a.endpoint(connector)+path, body)
	if err != nil {
		return Result{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "omnibot-buddy-tool-fabric")
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if secret != "" {
		if connector.AuthType == AuthAPIKey && connector.AuthHeader != "" {
			request.Header.Set(connector.AuthHeader, secret)
		} else {
			request.Header.Set("Authorization", "Bearer "+secret)
		}
	}
	response, err := a.client.Do(request)
	if err != nil {
		return Result{}, err
	}
	defer response.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if readErr != nil {
		return Result{Status: response.StatusCode}, readErr
	}
	if response.StatusCode >= 400 {
		var failure struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &failure)
		message := strings.TrimSpace(failure.Message)
		if message != "" {
			return Result{Status: response.StatusCode}, fmt.Errorf("github returned HTTP %d: %s", response.StatusCode, truncate(message, 200))
		}
		return Result{Status: response.StatusCode}, fmt.Errorf("github returned HTTP %d", response.StatusCode)
	}
	result := Result{Status: response.StatusCode}
	result.Evidence = append(result.Evidence, fmt.Sprintf("GitHub HTTP %d (%d bytes)", response.StatusCode, len(raw)))
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err == nil {
		if full, ok := parsed["full_name"].(string); ok {
			result.Evidence = append(result.Evidence, "repository "+full)
			result.Data = map[string]any{"full_name": full}
			if stars, ok := parsed["stargazers_count"].(float64); ok {
				result.Evidence = append(result.Evidence, fmt.Sprintf("%.0f stars", stars))
				result.Data["stars"] = stars
			}
			if private, ok := parsed["private"].(bool); ok {
				result.Data["private"] = private
			}
		}
		if list, ok := parsed["items"].([]any); ok {
			result.Evidence = append(result.Evidence, fmt.Sprintf("%d issues returned", len(list)))
			result.Data = map[string]any{"count": len(list)}
		}
		if number, ok := parsed["number"].(float64); ok {
			result.Evidence = append(result.Evidence, fmt.Sprintf("issue #%.0f", number))
			result.Data = map[string]any{"number": number}
		}
	}
	return result, nil
}

func (a *githubAdapter) Do(ctx context.Context, connector Connector, secret string, spec ActionSpec, params map[string]string) (Result, error) {
	owner, repo := params["owner"], params["repo"]
	if owner == "" || repo == "" {
		return Result{}, fmt.Errorf("%w: owner and repo are required", ErrInvalidRequest)
	}
	switch spec.Name {
	case "repo.get":
		return a.request(ctx, connector, secret, http.MethodGet, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo), nil)
	case "issues.list":
		return a.request(ctx, connector, secret, http.MethodGet, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/issues?per_page=20", nil)
	case "issue.create":
		title := strings.TrimSpace(params["title"])
		if title == "" {
			return Result{}, fmt.Errorf("%w: title is required", ErrInvalidRequest)
		}
		return a.request(ctx, connector, secret, http.MethodPost, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/issues", map[string]string{"title": title, "body": params["body"]})
	case "issue.comment":
		number := strings.TrimSpace(params["number"])
		if number == "" {
			return Result{}, fmt.Errorf("%w: number is required", ErrInvalidRequest)
		}
		return a.request(ctx, connector, secret, http.MethodPost, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/issues/"+url.PathEscape(number)+"/comments", map[string]string{"body": params["body"]})
	}
	return Result{}, fmt.Errorf("%w: unknown github action %q", ErrInvalidRequest, spec.Name)
}

func (a *githubAdapter) Test(ctx context.Context, connector Connector, secret string) (Result, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, a.endpoint(connector)+"/rate_limit", nil)
	if err != nil {
		return Result{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "omnibot-buddy-tool-fabric")
	if secret != "" {
		request.Header.Set("Authorization", "Bearer "+secret)
	}
	response, err := a.client.Do(request)
	if err != nil {
		return Result{}, err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<16))
	if response.StatusCode >= 400 {
		return Result{Status: response.StatusCode}, fmt.Errorf("github returned HTTP %d", response.StatusCode)
	}
	return Result{Status: response.StatusCode, Evidence: []string{fmt.Sprintf("GitHub reachable, HTTP %d", response.StatusCode)}}, nil
}

// ---------------- generic HTTP adapter (reads only) ----------------

type httpAdapter struct{ client *http.Client }

func (a *httpAdapter) Actions() []ActionSpec {
	return []ActionSpec{
		{Name: "http.get", Description: "Read a path from the configured HTTPS endpoint", Class: ClassRead, Scope: ScopeRead, Params: []string{"path"}, Idempotent: true},
	}
}

func (a *httpAdapter) Do(ctx context.Context, connector Connector, secret string, spec ActionSpec, params map[string]string) (Result, error) {
	if spec.Name != "http.get" {
		return Result{}, fmt.Errorf("%w: unknown http action %q", ErrInvalidRequest, spec.Name)
	}
	path := strings.TrimSpace(params["path"])
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "..") {
		return Result{}, fmt.Errorf("%w: path must be absolute and may not contain ..", ErrInvalidRequest)
	}
	endpoint := strings.TrimSuffix(connector.BaseURL, "/") + path
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Result{}, err
	}
	if secret != "" {
		switch connector.AuthType {
		case AuthAPIKey:
			header := connector.AuthHeader
			if header == "" {
				header = "X-API-Key"
			}
			request.Header.Set(header, secret)
		default:
			request.Header.Set("Authorization", "Bearer "+secret)
		}
	}
	request.Header.Set("User-Agent", "omnibot-buddy-tool-fabric")
	response, err := a.client.Do(request)
	if err != nil {
		return Result{}, err
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode >= 400 {
		return Result{Status: response.StatusCode}, fmt.Errorf("endpoint returned HTTP %d", response.StatusCode)
	}
	return Result{
		Status:   response.StatusCode,
		Evidence: []string{fmt.Sprintf("HTTP %d (%d bytes, content-type %s)", response.StatusCode, len(raw), response.Header.Get("Content-Type"))},
	}, nil
}

func (a *httpAdapter) Test(ctx context.Context, connector Connector, secret string) (Result, error) {
	return a.Do(ctx, connector, secret, ActionSpec{Name: "http.get"}, map[string]string{"path": "/"})
}

// ---------------- service ----------------

// Options tune execution. Defaults are production values; tests shorten them.
type Options struct {
	Now               func() time.Time
	Client            *http.Client
	Timeout           time.Duration
	ReadLimit         int
	WriteLimit        int
	Window            time.Duration
	CircuitThreshold  int
	CircuitCooldown   time.Duration
	ApprovalTTL       time.Duration
	AllowPrivateHosts bool
	MaxReceipts       int
	MaxActions        int
}

func defaultOptions() Options {
	return Options{
		Now:              time.Now,
		Timeout:          8 * time.Second,
		ReadLimit:        30,
		WriteLimit:       10,
		Window:           time.Minute,
		CircuitThreshold: 3,
		CircuitCooldown:  60 * time.Second,
		ApprovalTTL:      15 * time.Minute,
		MaxReceipts:      200,
		MaxActions:       200,
	}
}

// Service operates on one workspace's store.
type Service struct {
	store Store
	opts  Options
}

func NewService(store Store, opts Options) *Service {
	merged := defaultOptions()
	if opts.Now != nil {
		merged.Now = opts.Now
	}
	if opts.Client != nil {
		merged.Client = opts.Client
	}
	if merged.Client == nil {
		merged.Client = &http.Client{Timeout: 10 * time.Second}
	}
	for _, pair := range []struct {
		into *time.Duration
		from time.Duration
	}{
		{&merged.Timeout, opts.Timeout},
		{&merged.Window, opts.Window},
		{&merged.CircuitCooldown, opts.CircuitCooldown},
		{&merged.ApprovalTTL, opts.ApprovalTTL},
	} {
		if pair.from > 0 {
			*pair.into = pair.from
		}
	}
	for _, pair := range []struct{ into, from *int }{
		{&merged.ReadLimit, &opts.ReadLimit},
		{&merged.WriteLimit, &opts.WriteLimit},
		{&merged.CircuitThreshold, &opts.CircuitThreshold},
		{&merged.MaxReceipts, &opts.MaxReceipts},
		{&merged.MaxActions, &opts.MaxActions},
	} {
		if *pair.from > 0 {
			*pair.into = *pair.from
		}
	}
	merged.AllowPrivateHosts = opts.AllowPrivateHosts
	return &Service{store: store, opts: merged}
}

func (s *Service) now() time.Time { return s.opts.Now() }

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func normalizeScopes(scopes []string) ([]string, error) {
	allowed := map[string]bool{ScopeRead: true, ScopeWrite: true, ScopeSend: true, ScopeDelete: true, ScopeExecute: true}
	seen := map[string]bool{}
	out := []string{}
	for _, scope := range scopes {
		scope = strings.TrimSpace(scope)
		if scope == "" || seen[scope] {
			continue
		}
		if !allowed[scope] {
			return nil, fmt.Errorf("%w: unknown scope %q", ErrInvalidRequest, scope)
		}
		seen[scope] = true
		out = append(out, scope)
	}
	if len(out) == 0 {
		out = []string{ScopeRead}
	}
	sort.Strings(out)
	return out, nil
}

func hasScope(connector Connector, scope string) bool {
	for _, candidate := range connector.Scopes {
		if candidate == scope {
			return true
		}
	}
	return false
}

func (s *Service) validateConnector(connector Connector) (Connector, error) {
	connector.ID = strings.TrimSpace(connector.ID)
	connector.Name = strings.TrimSpace(connector.Name)
	connector.Kind = strings.TrimSpace(connector.Kind)
	connector.BaseURL = strings.TrimSuffix(strings.TrimSpace(connector.BaseURL), "/")
	if !idPattern.MatchString(connector.ID) {
		return Connector{}, fmt.Errorf("%w: connector id must match %s", ErrInvalidRequest, idPattern)
	}
	if connector.Name == "" {
		connector.Name = connector.ID
	}
	if !oneOf(connector.Kind, KindGitHub, KindHTTP) {
		return Connector{}, fmt.Errorf("%w: unknown connector kind %q", ErrInvalidRequest, connector.Kind)
	}
	scopes, err := normalizeScopes(connector.Scopes)
	if err != nil {
		return Connector{}, err
	}
	connector.Scopes = scopes
	if connector.AuthType == "" {
		if connector.Kind == KindGitHub {
			connector.AuthType = AuthBearer
		} else {
			connector.AuthType = AuthNone
		}
	}
	if !oneOf(connector.AuthType, AuthNone, AuthBearer, AuthAPIKey) {
		return Connector{}, fmt.Errorf("%w: unknown auth type %q", ErrInvalidRequest, connector.AuthType)
	}
	if connector.Kind == KindHTTP && connector.BaseURL == "" {
		return Connector{}, fmt.Errorf("%w: the http connector needs a base_url", ErrInvalidRequest)
	}
	if connector.Kind == KindHTTP && connector.AuthType == AuthAPIKey && connector.AuthHeader == "" {
		connector.AuthHeader = "X-API-Key"
	}
	if connector.BaseURL != "" {
		if err := s.checkURL(connector.BaseURL); err != nil {
			return Connector{}, err
		}
	}
	for key := range connector.Config {
		if len(key) > 60 || len(connector.Config[key]) > 200 {
			return Connector{}, fmt.Errorf("%w: config entry %q is too long", ErrInvalidRequest, key)
		}
	}
	if len(connector.Name) > 80 {
		return Connector{}, fmt.Errorf("%w: name is too long", ErrInvalidRequest)
	}
	if connector.State == "" {
		if connector.AuthType == AuthNone {
			connector.State = StateUnverified
		} else {
			connector.State = StateNeedsCredentials
		}
	}
	connector.Format = FormatConnector
	return connector, nil
}

func (s *Service) checkURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return fmt.Errorf("%w: base_url must be an absolute URL", ErrInvalidRequest)
	}
	if parsed.Scheme != "https" && !(s.opts.AllowPrivateHosts && parsed.Scheme == "http") {
		return fmt.Errorf("%w: base_url must use https", ErrInvalidRequest)
	}
	if s.opts.AllowPrivateHosts {
		return nil
	}
	host := parsed.Hostname()
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return fmt.Errorf("%w: localhost integrations are not allowed", ErrBlocked)
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return fmt.Errorf("%w: private network integrations are not allowed", ErrBlocked)
		}
	}
	return nil
}

// Connectors lists the workspace's connectors without secrets.
func (s *Service) Connectors() ([]Connector, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	out := append([]Connector(nil), snapshot.Connectors...)
	for index := range out {
		out[index].HasCredential = snapshot.Credentials[out[index].ID] != ""
	}
	return out, nil
}

// Connector returns one connector.
func (s *Service) Connector(id string) (Connector, error) {
	connectors, err := s.Connectors()
	if err != nil {
		return Connector{}, err
	}
	for _, connector := range connectors {
		if connector.ID == id {
			return connector, nil
		}
	}
	return Connector{}, fmt.Errorf("%w: connector %q", ErrNotFound, id)
}

// Connect creates or replaces a connector. Secrets are set separately.
func (s *Service) Connect(connector Connector, actor string) (Connector, error) {
	validated, err := s.validateConnector(connector)
	if err != nil {
		return Connector{}, err
	}
	err = s.store.Update(func(data *Data) error {
		now := s.now()
		for index, existing := range data.Connectors {
			if existing.ID == validated.ID {
				validated.CreatedAt = existing.CreatedAt
				validated.CreatedBy = existing.CreatedBy
				validated.LastCheckedAt = existing.LastCheckedAt
				validated.LastError = existing.LastError
				validated.State = existing.State
				if data.Credentials[validated.ID] != "" {
					validated.State = existing.State
				}
				data.Connectors[index] = validated
				return nil
			}
		}
		validated.CreatedAt = now
		validated.CreatedBy = actor
		data.Connectors = append(data.Connectors, validated)
		return nil
	})
	return validated, err
}

// SetCredential stores a secret for a connector. It is never returned by the API.
func (s *Service) SetCredential(id, secret, actor string) (Connector, error) {
	secret = strings.TrimSpace(secret)
	if secret == "" || len(secret) > 4096 {
		return Connector{}, fmt.Errorf("%w: credential must be 1-4096 characters", ErrInvalidRequest)
	}
	var connector Connector
	err := s.store.Update(func(data *Data) error {
		for index := range data.Connectors {
			if data.Connectors[index].ID != id {
				continue
			}
			if data.Connectors[index].AuthType == AuthNone {
				return fmt.Errorf("%w: connector %q does not use credentials", ErrInvalidRequest, id)
			}
			if data.Credentials == nil {
				data.Credentials = map[string]string{}
			}
			data.Credentials[id] = secret
			data.Connectors[index].State = StateUnverified
			data.Connectors[index].LastError = ""
			connector = data.Connectors[index]
			return nil
		}
		return fmt.Errorf("%w: connector %q", ErrNotFound, id)
	})
	return connector, err
}

// RevokeCredential removes the secret immediately. No cached copy is kept, so
// the next execution fails closed.
func (s *Service) RevokeCredential(id, actor string) (Connector, error) {
	var connector Connector
	err := s.store.Update(func(data *Data) error {
		for index := range data.Connectors {
			if data.Connectors[index].ID != id {
				continue
			}
			delete(data.Credentials, id)
			data.Connectors[index].State = StateRevoked
			data.Connectors[index].LastError = ""
			connector = data.Connectors[index]
			return nil
		}
		return fmt.Errorf("%w: connector %q", ErrNotFound, id)
	})
	if err == nil {
		connector.HasCredential = false
	}
	return connector, err
}

// Test performs a real reachability check against the connector endpoint.
func (s *Service) Test(ctx context.Context, id, actor string) (Receipt, error) {
	connector, secret, err := s.connectorWithSecret(id)
	if err != nil {
		return Receipt{}, err
	}
	adapter, ok := adapterFor(connector.Kind, s.opts.Client)
	if !ok {
		return Receipt{}, fmt.Errorf("%w: no adapter for %q", ErrInvalidRequest, connector.Kind)
	}
	started := s.now()
	ctx, cancel := context.WithTimeout(ctx, s.opts.Timeout)
	defer cancel()
	result, callErr := adapter.Test(ctx, connector, secret)
	receipt := s.receiptFor(connector, "connector.test", ClassRead, actor, "", started, result, callErr)
	state := StateReady
	if callErr != nil {
		state = StateUnverified
		receipt.Outcome = OutcomeError
		receipt.Error = callErr.Error()
	}
	_ = s.store.Update(func(data *Data) error {
		for index := range data.Connectors {
			if data.Connectors[index].ID == id {
				at := s.now()
				data.Connectors[index].LastCheckedAt = &at
				data.Connectors[index].LastError = receipt.Error
				if state == StateReady {
					data.Connectors[index].State = StateReady
				} else if data.Connectors[index].State != StateRevoked {
					data.Connectors[index].State = state
				}
			}
		}
		data.Receipts = appendCapped(data.Receipts, receipt, s.opts.MaxReceipts)
		return nil
	})
	if callErr != nil {
		return receipt, callErr
	}
	return receipt, nil
}

func (s *Service) connectorWithSecret(id string) (Connector, string, error) {
	var connector Connector
	secret := ""
	if err := s.store.Update(func(data *Data) error {
		for index := range data.Connectors {
			if data.Connectors[index].ID == id {
				connector = data.Connectors[index]
				secret = data.Credentials[id]
				return nil
			}
		}
		return fmt.Errorf("%w: connector %q", ErrNotFound, id)
	}); err != nil {
		return Connector{}, "", err
	}
	if connector.AuthType != AuthNone && secret == "" {
		return connector, "", fmt.Errorf("%w: %s", ErrCredentialMissing, id)
	}
	connector.HasCredential = secret != ""
	return connector, secret, nil
}

// Actions lists the adapter's capability catalog.
func (s *Service) ActionCatalog(id string) ([]ActionSpec, error) {
	connector, err := s.Connector(id)
	if err != nil {
		return nil, err
	}
	adapter, ok := adapterFor(connector.Kind, s.opts.Client)
	if !ok {
		return nil, fmt.Errorf("%w: no adapter for %q", ErrInvalidRequest, connector.Kind)
	}
	return adapter.Actions(), nil
}

// Execute runs a read immediately, or records a sensitive action for approval.
// Idempotency keys return the existing action instead of running twice.
func (s *Service) Execute(ctx context.Context, connectorID, actionName string, params map[string]string, idempotencyKey, actor string) (Action, Receipt, error) {
	connector, err := s.Connector(connectorID)
	if err != nil {
		return Action{}, Receipt{}, err
	}
	adapter, _ := adapterFor(connector.Kind, s.opts.Client)
	spec, ok := lookupAction(adapter, actionName)
	if !ok {
		return Action{}, Receipt{}, fmt.Errorf("%w: connector %q has no action %q", ErrInvalidRequest, connectorID, actionName)
	}
	if !hasScope(connector, spec.Scope) {
		return Action{}, Receipt{}, fmt.Errorf("%w: %s", ErrScopeMissing, spec.Scope)
	}
	for _, required := range spec.Params {
		if strings.TrimSpace(params[required]) == "" {
			return Action{}, Receipt{}, fmt.Errorf("%w: parameter %q is required", ErrInvalidRequest, required)
		}
	}
	for key := range params {
		if len(key) > 40 || len(params[key]) > 4000 {
			return Action{}, Receipt{}, fmt.Errorf("%w: parameter %q is too long", ErrInvalidRequest, key)
		}
	}
	if idempotencyKey != "" {
		if existing, found, err := s.findByIdempotency(connectorID, idempotencyKey); err != nil {
			return Action{}, Receipt{}, err
		} else if found {
			return existing, s.receiptByID(existing.ReceiptID), nil
		}
	}
	if spec.Class != ClassRead {
		action := Action{
			ID:             newID("act"),
			ConnectorID:    connectorID,
			Name:           actionName,
			Class:          spec.Class,
			Params:         params,
			Status:         StatusPending,
			IdempotencyKey: idempotencyKey,
			RequestedBy:    actor,
			CreatedAt:      s.now(),
		}
		if err := s.store.Update(func(data *Data) error {
			data.Actions = appendCapped(data.Actions, action, s.opts.MaxActions)
			return nil
		}); err != nil {
			return Action{}, Receipt{}, err
		}
		return action, Receipt{}, fmt.Errorf("%w: approval is required before execution", ErrApprovalRequired)
	}
	readConnector, secret, authErr := s.connectorWithSecret(connectorID)
	if authErr != nil {
		return Action{}, Receipt{}, authErr
	}
	receipt, err := s.run(ctx, readConnector, secret, spec, params, actor, "")
	action := Action{
		ID:             newID("act"),
		ConnectorID:    connectorID,
		Name:           actionName,
		Class:          spec.Class,
		Params:         params,
		Status:         StatusExecuted,
		IdempotencyKey: idempotencyKey,
		RequestedBy:    actor,
		CreatedAt:      s.now(),
		ExecutedAt:     &receipt.At,
		ReceiptID:      receipt.ID,
	}
	if err != nil {
		action.Status = StatusFailed
		action.Error = err.Error()
	}
	_ = s.store.Update(func(data *Data) error {
		data.Actions = appendCapped(data.Actions, action, s.opts.MaxActions)
		return nil
	})
	return action, receipt, err
}

func (s *Service) run(ctx context.Context, connector Connector, secret string, spec ActionSpec, params map[string]string, actor, approvedBy string) (Receipt, error) {
	started := s.now()
	if err := s.guard(connector, spec); err != nil {
		receipt := Receipt{
			ID: newID("rcp"), ConnectorID: connector.ID, Action: spec.Name, Class: spec.Class,
			Outcome: OutcomeBlocked, RequestedBy: actor, ApprovedBy: approvedBy,
			Error: err.Error(), At: s.now(),
		}
		_ = s.store.Update(func(data *Data) error {
			data.Receipts = appendCapped(data.Receipts, receipt, s.opts.MaxReceipts)
			return nil
		})
		return receipt, err
	}
	adapter, ok := adapterFor(connector.Kind, s.opts.Client)
	if !ok {
		return Receipt{}, fmt.Errorf("%w: no adapter for %q", ErrInvalidRequest, connector.Kind)
	}
	if spec.Class != ClassRead && (connector.AuthType != AuthNone && secret == "") {
		return Receipt{}, fmt.Errorf("%w: %s", ErrCredentialMissing, connector.ID)
	}
	runCtx, cancel := context.WithTimeout(ctx, s.opts.Timeout)
	defer cancel()
	var result Result
	var callErr error
	attempts := 1
	if spec.Class == ClassRead {
		attempts = 2
	}
	for attempt := 0; attempt < attempts; attempt++ {
		result, callErr = adapter.Do(runCtx, connector, secret, spec, params)
		if callErr == nil {
			break
		}
		if attempt+1 < attempts {
			select {
			case <-time.After(60 * time.Millisecond):
			case <-runCtx.Done():
				callErr = runCtx.Err()
			}
		}
	}
	receipt := s.receiptFor(connector, spec.Name, spec.Class, actor, approvedBy, started, result, callErr)
	_ = s.store.Update(func(data *Data) error {
		data.Receipts = appendCapped(data.Receipts, receipt, s.opts.MaxReceipts)
		s.recordOutcome(data, connector.ID, callErr == nil)
		return nil
	})
	return receipt, callErr
}

func (s *Service) guard(connector Connector, spec ActionSpec) error {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return err
	}
	now := s.now()
	if until, ok := snapshot.OpenUntil[connector.ID]; ok && now.Before(until) {
		return fmt.Errorf("%w: retry after %s", ErrCircuitOpen, until.UTC().Format(time.RFC3339))
	}
	limit := s.opts.ReadLimit
	if spec.Class != ClassRead {
		limit = s.opts.WriteLimit
	}
	window := snapshot.Recent[connector.ID]
	recent := 0
	for _, at := range window {
		if now.Sub(at) < s.opts.Window {
			recent++
		}
	}
	if recent >= limit {
		return fmt.Errorf("%w: %d calls in %s", ErrRateLimited, limit, s.opts.Window)
	}
	return nil
}

func (s *Service) recordOutcome(data *Data, connectorID string, ok bool) {
	now := s.now()
	if data.Recent == nil {
		data.Recent = map[string][]time.Time{}
	}
	window := data.Recent[connectorID]
	kept := window[:0]
	for _, at := range window {
		if now.Sub(at) < s.opts.Window {
			kept = append(kept, at)
		}
	}
	data.Recent[connectorID] = append(kept, now)
	if data.Failures == nil {
		data.Failures = map[string]int{}
	}
	if data.OpenUntil == nil {
		data.OpenUntil = map[string]time.Time{}
	}
	if ok {
		data.Failures[connectorID] = 0
		delete(data.OpenUntil, connectorID)
		return
	}
	data.Failures[connectorID]++
	if data.Failures[connectorID] >= s.opts.CircuitThreshold {
		data.OpenUntil[connectorID] = now.Add(s.opts.CircuitCooldown)
		data.Failures[connectorID] = 0
	}
}

func (s *Service) receiptFor(connector Connector, action, class, actor, approvedBy string, started time.Time, result Result, callErr error) Receipt {
	receipt := Receipt{
		ID:          newID("rcp"),
		ConnectorID: connector.ID,
		Action:      action,
		Class:       class,
		Outcome:     OutcomeOK,
		HTTPStatus:  result.Status,
		DurationMS:  s.now().Sub(started).Milliseconds(),
		RequestedBy: actor,
		ApprovedBy:  approvedBy,
		Evidence:    result.Evidence,
		At:          s.now(),
	}
	if callErr != nil {
		receipt.Outcome = OutcomeError
		receipt.Error = callErr.Error()
		if errors.Is(callErr, context.DeadlineExceeded) {
			receipt.Error = "execution timed out"
		}
	}
	return receipt
}

// Approve authorizes a pending sensitive action.
func (s *Service) Approve(id, actor string) (Action, error) {
	var action Action
	err := s.store.Update(func(data *Data) error {
		for index := range data.Actions {
			if data.Actions[index].ID != id {
				continue
			}
			current := data.Actions[index]
			if current.Status != StatusPending {
				return fmt.Errorf("%w: action is %s", ErrInvalidRequest, current.Status)
			}
			now := s.now()
			expires := now.Add(s.opts.ApprovalTTL)
			current.Status = StatusApproved
			current.ApprovedBy = actor
			current.SelfApproved = current.RequestedBy == actor
			current.ApprovedAt = &now
			current.ApprovalExpiresAt = &expires
			data.Actions[index] = current
			action = current
			return nil
		}
		return fmt.Errorf("%w: action %q", ErrNotFound, id)
	})
	return action, err
}

// Reject refuses a pending action.
func (s *Service) Reject(id, actor string) (Action, error) {
	var action Action
	err := s.store.Update(func(data *Data) error {
		for index := range data.Actions {
			if data.Actions[index].ID != id {
				continue
			}
			if data.Actions[index].Status != StatusPending {
				return fmt.Errorf("%w: action is %s", ErrInvalidRequest, data.Actions[index].Status)
			}
			data.Actions[index].Status = StatusRejected
			data.Actions[index].ApprovedBy = actor
			data.Actions[index].Error = "rejected by " + actor
			action = data.Actions[index]
			return nil
		}
		return fmt.Errorf("%w: action %q", ErrNotFound, id)
	})
	return action, err
}

// ExecuteApproved runs an approved sensitive action exactly once.
func (s *Service) ExecuteApproved(ctx context.Context, id, actor string) (Action, Receipt, error) {
	var action Action
	if err := s.store.Update(func(data *Data) error {
		for _, candidate := range data.Actions {
			if candidate.ID == id {
				action = candidate
				return nil
			}
		}
		return fmt.Errorf("%w: action %q", ErrNotFound, id)
	}); err != nil {
		return Action{}, Receipt{}, err
	}
	if action.Status == StatusExecuted {
		return action, s.receiptByID(action.ReceiptID), nil
	}
	if action.Status != StatusApproved {
		return action, Receipt{}, fmt.Errorf("%w: action is %s", ErrActionNotApproved, action.Status)
	}
	if action.ApprovalExpiresAt != nil && s.now().After(*action.ApprovalExpiresAt) {
		_ = s.store.Update(func(data *Data) error {
			for index := range data.Actions {
				if data.Actions[index].ID == id {
					data.Actions[index].Status = StatusExpired
				}
			}
			return nil
		})
		return action, Receipt{}, fmt.Errorf("%w: %s", ErrApprovalExpired, id)
	}
	connector, secret, err := s.connectorWithSecret(action.ConnectorID)
	if err != nil {
		return action, Receipt{}, err
	}
	adapter, _ := adapterFor(connector.Kind, s.opts.Client)
	spec, ok := lookupAction(adapter, action.Name)
	if !ok {
		return action, Receipt{}, fmt.Errorf("%w: unknown action %q", ErrInvalidRequest, action.Name)
	}
	if !hasScope(connector, spec.Scope) {
		return action, Receipt{}, fmt.Errorf("%w: %s", ErrScopeMissing, spec.Scope)
	}
	receipt, callErr := s.run(ctx, connector, secret, spec, action.Params, action.RequestedBy, action.ApprovedBy)
	status := StatusExecuted
	errorText := ""
	if callErr != nil {
		status = StatusFailed
		errorText = callErr.Error()
	}
	_ = s.store.Update(func(data *Data) error {
		for index := range data.Actions {
			if data.Actions[index].ID != id {
				continue
			}
			now := s.now()
			data.Actions[index].Status = status
			data.Actions[index].ExecutedAt = &now
			data.Actions[index].ReceiptID = receipt.ID
			data.Actions[index].Error = errorText
			action = data.Actions[index]
		}
		return nil
	})
	return action, receipt, callErr
}

func (s *Service) findByIdempotency(connectorID, key string) (Action, bool, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return Action{}, false, err
	}
	for _, action := range snapshot.Actions {
		if action.ConnectorID == connectorID && action.IdempotencyKey == key {
			return action, true, nil
		}
	}
	return Action{}, false, nil
}

func (s *Service) receiptByID(id string) Receipt {
	if id == "" {
		return Receipt{}
	}
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return Receipt{}
	}
	for _, receipt := range snapshot.Receipts {
		if receipt.ID == id {
			return receipt
		}
	}
	return Receipt{}
}

// Actions returns the workspace's approvals and executions.
func (s *Service) Actions() ([]Action, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	out := append([]Action(nil), snapshot.Actions...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// Receipts returns the append-only receipt log, newest first.
func (s *Service) Receipts() ([]Receipt, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	out := append([]Receipt(nil), snapshot.Receipts...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

// ---------------- storage ----------------

// Store persists one workspace's connector document.
type Store interface {
	Snapshot() (*Data, error)
	Update(fn func(*Data) error) error
}

type envelope struct {
	Version    int    `json:"version"`
	Cipher     string `json:"cipher"`
	Data       string `json:"data"`
	WrappedKey string `json:"wrapped_key,omitempty"`
	WrapNonce  string `json:"wrap_nonce,omitempty"`
}

const (
	storeAAD    = "cos-isi-toolfabric-store-v1"
	storeKeyAAD = "cos-isi-toolfabric-store-key-v1"
)

// EncryptedStore is an AES-256-GCM document store with its own data key wrapped
// by the workspace master key.
type EncryptedStore struct {
	mu     sync.Mutex
	path   string
	master cipher.AEAD
	dek    []byte
}

func NewEncryptedStore(path string, key []byte) (*EncryptedStore, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("tool fabric store key must be 32 bytes, got %d", len(key))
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
			return nil, fmt.Errorf("create tool fabric directory: %w", err)
		}
	}
	store := &EncryptedStore{path: path, master: aead}
	if _, err := store.load(); err != nil {
		return nil, err
	}
	return store, nil
}

func emptyData() *Data {
	return &Data{
		Format:      FormatStore,
		Connectors:  []Connector{},
		Credentials: map[string]string{},
		Actions:     []Action{},
		Receipts:    []Receipt{},
		Recent:      map[string][]time.Time{},
		Failures:    map[string]int{},
		OpenUntil:   map[string]time.Time{},
	}
}

func cloneData(in *Data) *Data {
	if in == nil {
		return emptyData()
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return emptyData()
	}
	out := emptyData()
	if err := json.Unmarshal(raw, out); err != nil {
		return emptyData()
	}
	if out.Connectors == nil {
		out.Connectors = []Connector{}
	}
	if out.Actions == nil {
		out.Actions = []Action{}
	}
	if out.Receipts == nil {
		out.Receipts = []Receipt{}
	}
	if out.Credentials == nil {
		out.Credentials = map[string]string{}
	}
	if out.Recent == nil {
		out.Recent = map[string][]time.Time{}
	}
	if out.Failures == nil {
		out.Failures = map[string]int{}
	}
	if out.OpenUntil == nil {
		out.OpenUntil = map[string]time.Time{}
	}
	return out
}

func (s *EncryptedStore) load() (*Data, error) {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return emptyData(), nil
	}
	if err != nil {
		return nil, err
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("tool fabric store is not valid JSON: %w", err)
	}
	if env.Cipher != "aes-256-gcm" {
		return nil, fmt.Errorf("unsupported tool fabric cipher %q", env.Cipher)
	}
	blob, err := base64.StdEncoding.DecodeString(env.Data)
	if err != nil {
		return nil, err
	}
	if len(blob) < 12 {
		return nil, errors.New("tool fabric store is truncated")
	}
	if env.WrappedKey != "" {
		wrapped, err := base64.StdEncoding.DecodeString(env.WrappedKey)
		if err != nil {
			return nil, err
		}
		wrapNonce, err := base64.StdEncoding.DecodeString(env.WrapNonce)
		if err != nil {
			return nil, err
		}
		if len(wrapped) < 12 || len(wrapNonce) != 12 {
			return nil, errors.New("tool fabric store has a malformed wrapped key")
		}
		dek, err := s.master.Open(nil, wrapNonce, wrapped, []byte(storeKeyAAD))
		if err != nil {
			return nil, errors.New("tool fabric data key could not be unwrapped (wrong master key or corrupt file)")
		}
		if len(dek) != 32 {
			return nil, errors.New("tool fabric data key has the wrong length")
		}
		block, err := aes.NewCipher(dek)
		if err != nil {
			return nil, err
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		plain, err := aead.Open(nil, blob[:12], blob[12:], []byte(storeAAD))
		if err != nil {
			return nil, errors.New("tool fabric store could not be decrypted")
		}
		s.dek = append([]byte(nil), dek...)
		return decodeData(plain)
	}
	plain, err := s.master.Open(nil, blob[:12], blob[12:], []byte(storeAAD))
	if err != nil {
		return nil, errors.New("tool fabric store could not be decrypted (wrong master key or corrupt file)")
	}
	return decodeData(plain)
}

func decodeData(plain []byte) (*Data, error) {
	out := emptyData()
	if err := json.Unmarshal(plain, out); err != nil {
		return nil, err
	}
	return cloneData(out), nil
}

func (s *EncryptedStore) save(data *Data) error {
	plain, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if s.dek == nil {
		dek := make([]byte, 32)
		if _, err := rand.Read(dek); err != nil {
			return err
		}
		s.dek = dek
	}
	block, err := aes.NewCipher(s.dek)
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := aead.Seal(nil, nonce, plain, []byte(storeAAD))
	wrapNonce := make([]byte, 12)
	if _, err := rand.Read(wrapNonce); err != nil {
		return err
	}
	wrapped := s.master.Seal(nil, wrapNonce, s.dek, []byte(storeKeyAAD))
	env := envelope{
		Version:    2,
		Cipher:     "aes-256-gcm",
		Data:       base64.StdEncoding.EncodeToString(append(nonce, sealed...)),
		WrappedKey: base64.StdEncoding.EncodeToString(wrapped),
		WrapNonce:  base64.StdEncoding.EncodeToString(wrapNonce),
	}
	out, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Snapshot returns the stored document.
func (s *EncryptedStore) Snapshot() (*Data, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

// Update applies fn to a copy and writes it atomically.
func (s *EncryptedStore) Update(fn func(*Data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.load()
	if err != nil {
		return err
	}
	next := cloneData(current)
	if err := fn(next); err != nil {
		return err
	}
	return s.save(next)
}

// Rotate re-encrypts under a fresh data key.
func (s *EncryptedStore) Rotate() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.load()
	if err != nil {
		return err
	}
	s.dek = nil
	return s.save(current)
}

// KeyID is a short, non-secret fingerprint of the active data key.
func (s *EncryptedStore) KeyID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dek == nil {
		return "legacy-master-key"
	}
	sum := sha256.Sum256(s.dek)
	return hex.EncodeToString(sum[:6])
}

// Registry keeps one encrypted tool fabric store per workspace.
type Registry struct {
	mu     sync.Mutex
	dir    string
	key    []byte
	opts   Options
	stores map[string]*EncryptedStore
}

var workspacePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func NewRegistry(dir string, key []byte, opts Options) (*Registry, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("tool fabric registry key must be 32 bytes, got %d", len(key))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create tool fabric registry: %w", err)
	}
	return &Registry{dir: dir, key: append([]byte(nil), key...), opts: opts, stores: map[string]*EncryptedStore{}}, nil
}

func (r *Registry) Store(workspaceID string) (*EncryptedStore, error) {
	if !workspacePattern.MatchString(workspaceID) {
		return nil, fmt.Errorf("%w: workspace id %q is not valid", ErrInvalidRequest, workspaceID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if store, ok := r.stores[workspaceID]; ok {
		return store, nil
	}
	store, err := NewEncryptedStore(filepath.Join(r.dir, workspaceID+".toolfabric.enc.json"), r.key)
	if err != nil {
		return nil, err
	}
	r.stores[workspaceID] = store
	return store, nil
}

func (r *Registry) Service(workspaceID string) (*Service, error) {
	store, err := r.Store(workspaceID)
	if err != nil {
		return nil, err
	}
	return NewService(store, r.opts), nil
}

func (r *Registry) Rotate(workspaceID string) (string, string, error) {
	if !workspacePattern.MatchString(workspaceID) {
		return "", "", fmt.Errorf("%w: workspace id %q is not valid", ErrInvalidRequest, workspaceID)
	}
	path := filepath.Join(r.dir, workspaceID+".toolfabric.enc.json")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "not-created", "not-created", nil
	}
	store, err := r.Store(workspaceID)
	if err != nil {
		return "", "", err
	}
	before := store.KeyID()
	if err := store.Rotate(); err != nil {
		return before, "", err
	}
	return before, store.KeyID(), nil
}

// Summary reports connectors, pending approvals and receipts for preservation.
func (r *Registry) Summary(workspaceID string) (map[string]any, error) {
	store, err := r.Store(workspaceID)
	if err != nil {
		return nil, err
	}
	snapshot, err := store.Snapshot()
	if err != nil {
		return nil, err
	}
	pending := 0
	for _, action := range snapshot.Actions {
		if action.Status == StatusPending || action.Status == StatusApproved {
			pending++
		}
	}
	return map[string]any{
		"connectors": len(snapshot.Connectors),
		"receipts":   len(snapshot.Receipts),
		"pending":    pending,
	}, nil
}

// ---------------- helpers ----------------

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func appendCapped[T any](items []T, item T, limit int) []T {
	items = append(items, item)
	if limit > 0 && len(items) > limit {
		items = items[len(items)-limit:]
	}
	return items
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit]
}

func newID(prefix string) string {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return prefix + "_" + fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return prefix + "_" + hex.EncodeToString(raw)
}
