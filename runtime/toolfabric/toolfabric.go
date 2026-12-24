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
	"crypto/hmac"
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

	// ExecutionStatus is the evidence-backed verdict recorded for every
	// operation. It separates a provider success from a rejection, a failure the
	// provider reported, and an execution whose result is unknown because no
	// response arrived.
	ExecSucceeded = "SUCCEEDED"
	ExecFailed    = "FAILED"
	ExecRejected  = "REJECTED"
	ExecPending   = "PENDING_APPROVAL"
	ExecUnknown   = "UNKNOWN"

	FormatConnector = "omnibot-connector/v1"
	FormatAdapter   = "omnibot-adapter/v1"
	FormatStore     = "omnibot-toolfabric-store/v1"

	receiptSigningContext = "omnibot-toolfabric-receipt-signing-v1"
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

	// Negotiated capabilities. An action must be advertised by the adapter and
	// allowed by the connector's declared scopes, and the recorded set is what
	// execution is checked against after activation.
	Adapter      string       `json:"adapter,omitempty"`
	Capabilities []string     `json:"capabilities,omitempty"`
	NegotiatedAt *time.Time   `json:"negotiated_at,omitempty"`
	Activated    bool         `json:"activated"`
	Negotiation  *Negotiation `json:"negotiation,omitempty"`
}

// Negotiation is the recorded capability agreement for one connector. It is
// produced without contacting the provider, so it can run before activation.
type Negotiation struct {
	Adapter         string    `json:"adapter"`
	DeclaredScopes  []string  `json:"declared_scopes"`
	SupportedScopes []string  `json:"supported_scopes"`
	Capabilities    []string  `json:"capabilities"`
	Unsupported     []string  `json:"unsupported_actions,omitempty"`
	Blockers        []string  `json:"blockers,omitempty"`
	Activated       bool      `json:"activated"`
	At              time.Time `json:"at"`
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
	ExecutionStatus   string            `json:"execution_status,omitempty"`
	Digest            string            `json:"digest,omitempty"`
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
	Status      string    `json:"status,omitempty"`
	HTTPStatus  int       `json:"http_status,omitempty"`
	DurationMS  int64     `json:"duration_ms"`
	RequestedBy string    `json:"requested_by,omitempty"`
	ApprovedBy  string    `json:"approved_by,omitempty"`
	Evidence    []string  `json:"evidence,omitempty"`
	Error       string    `json:"error,omitempty"`
	At          time.Time `json:"at"`

	// Receipts are signed with a per-workspace HMAC key derived from the master
	// key, so a stored or exported receipt can be checked for tampering without
	// exposing anything secret.
	Signature          string `json:"signature,omitempty"`
	SignatureAlgorithm string `json:"signature_algorithm,omitempty"`
	SignerKeyID        string `json:"signer_key_id,omitempty"`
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

// Preview describes what an action would do. Prepare returns it so a person can
// review the exact request, scope, endpoint and blockers before anything is
// requested or approved.
type Preview struct {
	ConnectorID        string            `json:"connector_id"`
	ConnectorName      string            `json:"connector_name"`
	Action             string            `json:"action"`
	Description        string            `json:"description,omitempty"`
	Class              string            `json:"class"`
	Scope              string            `json:"scope"`
	ScopeDeclared      bool              `json:"scope_declared"`
	CapabilityDeclared bool              `json:"capability_declared"`
	RequiresApproval   bool              `json:"requires_approval"`
	Method             string            `json:"method,omitempty"`
	Endpoint           string            `json:"endpoint,omitempty"`
	Params             map[string]string `json:"params,omitempty"`
	Redacted           []string          `json:"redacted,omitempty"`
	MissingParams      []string          `json:"missing_params,omitempty"`
	CredentialRequired bool              `json:"credential_required"`
	CredentialPresent  bool              `json:"credential_present"`
	Activated          bool              `json:"activated"`
	Circuit            string            `json:"circuit"`
	RateLimitRemaining int               `json:"rate_limit_remaining"`
	TimeoutMS          int64             `json:"timeout_ms"`
	ApprovalTTLSeconds int64             `json:"approval_ttl_seconds"`
	Blockers           []string          `json:"blockers,omitempty"`
	Ready              bool              `json:"ready"`
	Digest             string            `json:"digest"`
	PreparedAt         time.Time         `json:"prepared_at"`
}

// requestDescriber lets an adapter describe the outbound request without making
// it, so Prepare can show the endpoint and method.
type requestDescriber interface {
	Describe(connector Connector, spec ActionSpec, params map[string]string) (method, endpoint string)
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

func (a *githubAdapter) Describe(connector Connector, spec ActionSpec, params map[string]string) (string, string) {
	base := a.endpoint(connector)
	owner, repo := url.PathEscape(params["owner"]), url.PathEscape(params["repo"])
	switch spec.Name {
	case "repo.get":
		return http.MethodGet, base + "/repos/" + owner + "/" + repo
	case "issues.list":
		return http.MethodGet, base + "/repos/" + owner + "/" + repo + "/issues?per_page=20"
	case "issue.create":
		return http.MethodPost, base + "/repos/" + owner + "/" + repo + "/issues"
	case "issue.comment":
		return http.MethodPost, base + "/repos/" + owner + "/" + repo + "/issues/" + url.PathEscape(params["number"]) + "/comments"
	}
	return "", ""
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

func (a *httpAdapter) Describe(connector Connector, spec ActionSpec, params map[string]string) (string, string) {
	path := strings.TrimSpace(params["path"])
	if spec.Name != "http.get" || !strings.HasPrefix(path, "/") || strings.Contains(path, "..") {
		return "", ""
	}
	return http.MethodGet, strings.TrimSuffix(connector.BaseURL, "/") + path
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
	// SigningKey signs receipts. The registry derives one per installation and
	// keeps it in memory; it is never written to the connector document.
	SigningKey []byte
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
	store    Store
	opts     Options
	signer   []byte
	signerID string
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
	service := &Service{store: store, opts: merged}
	if len(opts.SigningKey) == 32 {
		service.signer = append([]byte(nil), opts.SigningKey...)
		sum := sha256.Sum256(service.signer)
		service.signerID = hex.EncodeToString(sum[:8])
	}
	return service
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
				// Keep the negotiated capability set only while the adapter, target
				// and declared scopes are unchanged. A scope change requires a fresh
				// negotiation rather than silently widening what may run.
				if existing.Kind == validated.Kind && existing.BaseURL == validated.BaseURL &&
					strings.Join(existing.Scopes, ",") == strings.Join(validated.Scopes, ",") {
					validated.Adapter = existing.Adapter
					validated.Capabilities = existing.Capabilities
					validated.NegotiatedAt = existing.NegotiatedAt
					validated.Activated = existing.Activated
					validated.Negotiation = existing.Negotiation
				}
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
			// Activation is negotiated again against the new credential.
			data.Connectors[index].NegotiatedAt = nil
			data.Connectors[index].Activated = false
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
			data.Connectors[index].NegotiatedAt = nil
			data.Connectors[index].Activated = false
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

// Negotiate performs capability negotiation before activation: it asks the
// adapter what it can do, keeps only the operations the declared scopes allow,
// and records the agreement. It does not contact the provider, so it is safe to
// run before a credential exists.
func (s *Service) Negotiate(id string) (Connector, Negotiation, error) {
	connector, err := s.Connector(id)
	if err != nil {
		return Connector{}, Negotiation{}, err
	}
	negotiation, err := s.negotiate(connector)
	if err != nil {
		return Connector{}, Negotiation{}, err
	}
	var updated Connector
	if err := s.store.Update(func(data *Data) error {
		for index := range data.Connectors {
			if data.Connectors[index].ID != id {
				continue
			}
			current := data.Connectors[index]
			current.Adapter = negotiation.Adapter
			current.Capabilities = append([]string(nil), negotiation.Capabilities...)
			at := negotiation.At
			current.NegotiatedAt = &at
			current.Activated = negotiation.Activated
			current.Negotiation = &negotiation
			data.Connectors[index] = current
			updated = current
			return nil
		}
		return fmt.Errorf("%w: connector %q", ErrNotFound, id)
	}); err != nil {
		return Connector{}, Negotiation{}, err
	}
	updated.HasCredential = connector.HasCredential
	return updated, negotiation, nil
}

func (s *Service) negotiate(connector Connector) (Negotiation, error) {
	adapter, ok := adapterFor(connector.Kind, s.opts.Client)
	if !ok {
		return Negotiation{}, fmt.Errorf("%w: no adapter for %q", ErrInvalidRequest, connector.Kind)
	}
	negotiation := Negotiation{
		Adapter:         FormatAdapter + "/" + connector.Kind,
		DeclaredScopes:  append([]string(nil), connector.Scopes...),
		SupportedScopes: []string{},
		Capabilities:    []string{},
		At:              s.now(),
	}
	seen := map[string]bool{}
	for _, spec := range adapter.Actions() {
		if !seen[spec.Scope] {
			seen[spec.Scope] = true
			negotiation.SupportedScopes = append(negotiation.SupportedScopes, spec.Scope)
		}
		if hasScope(connector, spec.Scope) {
			negotiation.Capabilities = append(negotiation.Capabilities, spec.Name)
		} else {
			negotiation.Unsupported = append(negotiation.Unsupported, spec.Name+" (needs "+spec.Scope+")")
		}
	}
	sort.Strings(negotiation.SupportedScopes)
	if len(negotiation.Capabilities) == 0 {
		negotiation.Blockers = append(negotiation.Blockers, "no adapter action fits the declared scopes")
	}
	if connector.State == StateRevoked {
		negotiation.Blockers = append(negotiation.Blockers, "the credential was revoked; set a new credential to activate")
	}
	if connector.AuthType != AuthNone && !connector.HasCredential {
		negotiation.Blockers = append(negotiation.Blockers, "a user-supplied credential is required before activation")
	}
	negotiation.Activated = len(negotiation.Blockers) == 0
	return negotiation, nil
}

// ensureNegotiated upgrades connectors created before negotiation existed. It
// records the negotiated capability set once; a later scope change invalidates
// it and forces a fresh negotiation.
func (s *Service) ensureNegotiated(connector Connector) (Connector, error) {
	if connector.NegotiatedAt != nil {
		return connector, nil
	}
	negotiation, err := s.negotiate(connector)
	if err != nil {
		return connector, err
	}
	at := negotiation.At
	connector.Adapter = negotiation.Adapter
	connector.Capabilities = append([]string(nil), negotiation.Capabilities...)
	connector.NegotiatedAt = &at
	connector.Activated = negotiation.Activated
	connector.Negotiation = &negotiation
	if err := s.store.Update(func(data *Data) error {
		for index := range data.Connectors {
			if data.Connectors[index].ID != connector.ID {
				continue
			}
			current := data.Connectors[index]
			current.Adapter = connector.Adapter
			current.Capabilities = connector.Capabilities
			current.NegotiatedAt = connector.NegotiatedAt
			current.Activated = connector.Activated
			current.Negotiation = connector.Negotiation
			data.Connectors[index] = current
		}
		return nil
	}); err != nil {
		return connector, err
	}
	return connector, nil
}

func capabilityDeclared(connector Connector, action string) bool {
	for _, name := range connector.Capabilities {
		if name == action {
			return true
		}
	}
	return false
}

// Prepare describes an action without running it. It never contacts the
// provider and records no action or receipt; the only write is the connector's
// one-time negotiation metadata. It is the review step before a request or an
// approval.
func (s *Service) Prepare(connectorID, actionName string, params map[string]string) (Preview, error) {
	connector, err := s.Connector(connectorID)
	if err != nil {
		return Preview{}, err
	}
	connector, err = s.ensureNegotiated(connector)
	if err != nil {
		return Preview{}, err
	}
	adapter, _ := adapterFor(connector.Kind, s.opts.Client)
	spec, ok := lookupAction(adapter, actionName)
	if !ok {
		return Preview{}, fmt.Errorf("%w: connector %q has no action %q", ErrInvalidRequest, connectorID, actionName)
	}
	preview := Preview{
		ConnectorID:        connector.ID,
		ConnectorName:      connector.Name,
		Action:             spec.Name,
		Description:        spec.Description,
		Class:              spec.Class,
		Scope:              spec.Scope,
		ScopeDeclared:      hasScope(connector, spec.Scope),
		CapabilityDeclared: capabilityDeclared(connector, spec.Name),
		RequiresApproval:   spec.Class != ClassRead || spec.Sensitive,
		CredentialRequired: connector.AuthType != AuthNone,
		CredentialPresent:  connector.HasCredential,
		Activated:          connector.Activated,
		Circuit:            "closed",
		TimeoutMS:          s.opts.Timeout.Milliseconds(),
		ApprovalTTLSeconds: int64(s.opts.ApprovalTTL.Seconds()),
		Redacted:           []string{},
		MissingParams:      []string{},
		Blockers:           []string{},
		Digest:             actionDigest(connectorID, spec.Name, spec.Class, spec.Scope, params),
		PreparedAt:         s.now(),
	}
	preview.Params, preview.Redacted = redactParams(params)
	for _, required := range spec.Params {
		if strings.TrimSpace(params[required]) == "" {
			preview.MissingParams = append(preview.MissingParams, required)
		}
	}
	if descriptor, ok := adapter.(requestDescriber); ok {
		preview.Method, preview.Endpoint = descriptor.Describe(connector, spec, params)
	}
	if snapshot, err := s.store.Snapshot(); err == nil {
		now := s.now()
		count := 0
		for _, at := range snapshot.Recent[connector.ID] {
			if now.Sub(at) < s.opts.Window {
				count++
			}
		}
		limit := s.opts.ReadLimit
		if spec.Class != ClassRead {
			limit = s.opts.WriteLimit
		}
		preview.RateLimitRemaining = limit - count
		if preview.RateLimitRemaining < 0 {
			preview.RateLimitRemaining = 0
		}
		if until, open := snapshot.OpenUntil[connector.ID]; open && now.Before(until) {
			preview.Circuit = "open until " + until.UTC().Format(time.RFC3339)
		}
	}
	if !preview.ScopeDeclared {
		preview.Blockers = append(preview.Blockers, fmt.Sprintf("scope %q is not declared on this connector", spec.Scope))
	}
	if !preview.CapabilityDeclared {
		preview.Blockers = append(preview.Blockers, "the action is outside the negotiated capability set")
	}
	if len(preview.MissingParams) > 0 {
		preview.Blockers = append(preview.Blockers, "missing required parameters: "+strings.Join(preview.MissingParams, ", "))
	}
	if preview.CredentialRequired && !preview.CredentialPresent {
		preview.Blockers = append(preview.Blockers, "no user-supplied credential is stored for this connector")
	}
	if preview.Circuit != "closed" {
		preview.Blockers = append(preview.Blockers, "the connector circuit breaker is open")
	}
	if preview.RateLimitRemaining <= 0 {
		preview.Blockers = append(preview.Blockers, "the connector rate limit for this window is exhausted")
	}
	preview.Ready = len(preview.Blockers) == 0
	return preview, nil
}

func actionDigest(connectorID, action, class, scope string, params map[string]string) string {
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var builder strings.Builder
	builder.WriteString("omnibot-toolfabric-action-v1\n")
	builder.WriteString(connectorID + "\n" + action + "\n" + class + "\n" + scope + "\n")
	for _, key := range keys {
		builder.WriteString(key + "=" + params[key] + "\n")
	}
	sum := sha256.Sum256([]byte(builder.String()))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func redactParams(params map[string]string) (map[string]string, []string) {
	out := make(map[string]string, len(params))
	redacted := []string{}
	for key, value := range params {
		if sensitiveParam(key) {
			out[key] = "[redacted]"
			redacted = append(redacted, key)
			continue
		}
		out[key] = value
	}
	sort.Strings(redacted)
	return out, redacted
}

func sensitiveParam(key string) bool {
	lower := strings.ToLower(key)
	for _, marker := range []string{"secret", "token", "password", "credential", "apikey", "api_key", "authorization"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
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
	connector, err = s.ensureNegotiated(connector)
	if err != nil {
		return Action{}, Receipt{}, err
	}
	if !capabilityDeclared(connector, spec.Name) {
		return Action{}, Receipt{}, fmt.Errorf("%w: %q is outside the negotiated capability set of %q", ErrScopeMissing, actionName, connectorID)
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
		existing, found, err := s.findByIdempotency(connectorID, spec, params, idempotencyKey)
		if err != nil {
			return Action{}, Receipt{}, err
		}
		if found {
			if existing.Status == StatusPending || existing.Status == StatusApproved {
				// The operation is still waiting for a person; a replay must keep
				// asking for approval rather than look like a completed call.
				return existing, Receipt{}, fmt.Errorf("%w: action %s is already awaiting approval", ErrApprovalRequired, existing.ID)
			}
			return existing, s.receiptByID(existing.ReceiptID), nil
		}
	}
	if spec.Class != ClassRead {
		action := Action{
			ID:              newID("act"),
			ConnectorID:     connectorID,
			Name:            actionName,
			Class:           spec.Class,
			Params:          params,
			Status:          StatusPending,
			ExecutionStatus: ExecPending,
			Digest:          actionDigest(connectorID, spec.Name, spec.Class, spec.Scope, params),
			IdempotencyKey:  idempotencyKey,
			RequestedBy:     actor,
			CreatedAt:       s.now(),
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
		ID:              newID("act"),
		ConnectorID:     connectorID,
		Name:            actionName,
		Class:           spec.Class,
		Params:          params,
		Status:          StatusExecuted,
		ExecutionStatus: receipt.Status,
		Digest:          actionDigest(connectorID, spec.Name, spec.Class, spec.Scope, params),
		IdempotencyKey:  idempotencyKey,
		RequestedBy:     actor,
		CreatedAt:       s.now(),
		ExecutedAt:      &receipt.At,
		ReceiptID:       receipt.ID,
	}
	if err != nil {
		action.Status = StatusFailed
		action.ExecutionStatus = receipt.Status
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
			Outcome: OutcomeBlocked, Status: ExecRejected, RequestedBy: actor, ApprovedBy: approvedBy,
			Error: err.Error(), At: s.now(),
		}
		s.signReceipt(&receipt)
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
		Status:      ExecSucceeded,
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
		switch {
		case errors.Is(callErr, context.DeadlineExceeded), errors.Is(callErr, context.Canceled):
			// The request may have reached the provider before the deadline, so
			// the honest verdict is unknown rather than failed or succeeded.
			receipt.Status = ExecUnknown
			receipt.Error = "execution timed out; the provider may or may not have received it"
		case result.Status >= 400:
			receipt.Status = ExecFailed
		default:
			// No HTTP response arrived at all.
			receipt.Status = ExecUnknown
		}
	}
	s.signReceipt(&receipt)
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
			data.Actions[index].ExecutionStatus = ExecRejected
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
					data.Actions[index].ExecutionStatus = ExecRejected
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
			data.Actions[index].ExecutionStatus = receipt.Status
			data.Actions[index].ExecutedAt = &now
			data.Actions[index].ReceiptID = receipt.ID
			data.Actions[index].Error = errorText
			action = data.Actions[index]
		}
		return nil
	})
	return action, receipt, callErr
}

// VerifyReceipt recomputes the HMAC over the stored fields. A changed field, a
// different signing key or a missing signature fails verification.
func (s *Service) VerifyReceipt(receipt Receipt) (bool, string) {
	digest := sha256.Sum256(receiptPayload(receipt))
	digestText := "sha256:" + hex.EncodeToString(digest[:])
	if len(s.signer) == 0 {
		return false, "no receipt signing key is configured"
	}
	if receipt.Signature == "" {
		return false, "receipt has no signature"
	}
	if receipt.SignerKeyID != s.signerID {
		return false, "receipt was signed by a different workspace key"
	}
	provided, err := hex.DecodeString(strings.TrimPrefix(receipt.Signature, "hmac-sha256:"))
	if err != nil {
		return false, "receipt signature is malformed"
	}
	mac := hmac.New(sha256.New, s.signer)
	mac.Write(receiptPayload(receipt))
	if !hmac.Equal(provided, mac.Sum(nil)) {
		return false, "receipt fields no longer match the signature"
	}
	return true, "signature valid over " + digestText
}

// VerifyReceiptByID verifies one stored receipt.
func (s *Service) VerifyReceiptByID(id string) (Receipt, bool, string, error) {
	receipt := s.receiptByID(id)
	if receipt.ID == "" {
		return Receipt{}, false, "", fmt.Errorf("%w: receipt %q", ErrNotFound, id)
	}
	valid, reason := s.VerifyReceipt(receipt)
	return receipt, valid, reason, nil
}

type receiptPayloadFields struct {
	ID          string    `json:"id"`
	ConnectorID string    `json:"connector_id"`
	Action      string    `json:"action"`
	Class       string    `json:"class"`
	Outcome     string    `json:"outcome"`
	Status      string    `json:"status"`
	HTTPStatus  int       `json:"http_status,omitempty"`
	DurationMS  int64     `json:"duration_ms"`
	RequestedBy string    `json:"requested_by,omitempty"`
	ApprovedBy  string    `json:"approved_by,omitempty"`
	Evidence    []string  `json:"evidence,omitempty"`
	Error       string    `json:"error,omitempty"`
	At          time.Time `json:"at"`
}

func receiptPayload(receipt Receipt) []byte {
	raw, _ := json.Marshal(receiptPayloadFields{
		ID:          receipt.ID,
		ConnectorID: receipt.ConnectorID,
		Action:      receipt.Action,
		Class:       receipt.Class,
		Outcome:     receipt.Outcome,
		Status:      receipt.Status,
		HTTPStatus:  receipt.HTTPStatus,
		DurationMS:  receipt.DurationMS,
		RequestedBy: receipt.RequestedBy,
		ApprovedBy:  receipt.ApprovedBy,
		Evidence:    receipt.Evidence,
		Error:       receipt.Error,
		At:          receipt.At,
	})
	return raw
}

func (s *Service) signReceipt(receipt *Receipt) {
	receipt.SignatureAlgorithm = "HMAC-SHA256"
	receipt.SignerKeyID = s.signerID
	if len(s.signer) == 0 {
		receipt.Signature = ""
		return
	}
	mac := hmac.New(sha256.New, s.signer)
	mac.Write(receiptPayload(*receipt))
	receipt.Signature = "hmac-sha256:" + hex.EncodeToString(mac.Sum(nil))
}

// findByIdempotency resolves a replay. A key is bound to the operation that
// first used it: reusing it for another action is rejected instead of silently
// returning the earlier result.
func (s *Service) findByIdempotency(connectorID string, spec ActionSpec, params map[string]string, key string) (Action, bool, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return Action{}, false, err
	}
	digest := actionDigest(connectorID, spec.Name, spec.Class, spec.Scope, params)
	for _, action := range snapshot.Actions {
		if action.ConnectorID != connectorID || action.IdempotencyKey != key {
			continue
		}
		if action.Name != spec.Name || (action.Digest != "" && action.Digest != digest) {
			return Action{}, false, fmt.Errorf("%w: idempotency key %q was already used for %s", ErrInvalidRequest, key, action.Name)
		}
		return action, true, nil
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
	mu         sync.Mutex
	dir        string
	key        []byte
	signingKey []byte
	opts       Options
	stores     map[string]*EncryptedStore
}

var workspacePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func NewRegistry(dir string, key []byte, opts Options) (*Registry, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("tool fabric registry key must be 32 bytes, got %d", len(key))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create tool fabric registry: %w", err)
	}
	signing := sha256.Sum256(append(append([]byte(nil), key...), []byte(receiptSigningContext)...))
	return &Registry{
		dir:        dir,
		key:        append([]byte(nil), key...),
		signingKey: signing[:],
		opts:       opts,
		stores:     map[string]*EncryptedStore{},
	}, nil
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
	opts := r.opts
	opts.SigningKey = r.signingKey
	return NewService(store, opts), nil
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
