package aiconnect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// ErrCredentialsRequired means the profile is waiting for the user's own
// credential. It is a state, not a failure: the engine records AUTH_REQUIRED.
var ErrCredentialsRequired = errors.New("credentials required")

var profileIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

type entry struct {
	mu      sync.Mutex
	profile Profile
	adapter Adapter
	cred    *Credential
}

type engineConfig struct {
	store      Store
	configs    ConfigStore
	profiles   []Profile
	candidates []DiscoveryCandidate
	client     *http.Client
	now        func() time.Time
}

// Option configures an Engine.
type Option func(*engineConfig)

// WithStore attaches an encrypted credential store.
func WithStore(store Store) Option { return func(c *engineConfig) { c.store = store } }

// WithDiscoveryCandidates overrides the endpoints probed by Discover.
func WithDiscoveryCandidates(candidates []DiscoveryCandidate) Option {
	return func(c *engineConfig) { c.candidates = candidates }
}

// WithConfigStore attaches persistence for the non-secret profile settings.
func WithConfigStore(configs ConfigStore) Option {
	return func(c *engineConfig) { c.configs = configs }
}

// WithProfiles replaces the built-in profile set (used by tests and by
// deployments that ship their own catalogue).
func WithProfiles(profiles []Profile) Option {
	return func(c *engineConfig) { c.profiles = profiles }
}

// WithHTTPClient injects the client used for every adapter call.
func WithHTTPClient(client *http.Client) Option {
	return func(c *engineConfig) { c.client = client }
}

// WithClock overrides time for deterministic tests.
func WithClock(now func() time.Time) Option {
	return func(c *engineConfig) { c.now = now }
}

// Engine is the connection registry: discovery, authentication, capability
// negotiation, verification, routing and recovery.
type Engine struct {
	mu         sync.RWMutex
	entries    map[string]*entry
	order      []string
	store      Store
	configs    ConfigStore
	candidates []DiscoveryCandidate
	client     *http.Client
	now        func() time.Time
	ready      bool
}

// NewEngine builds an engine and registers the default profile catalogue.
func NewEngine(opts ...Option) *Engine {
	cfg := engineConfig{profiles: DefaultProfiles(), candidates: LocalCandidates(), now: nowUTC}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.client == nil {
		cfg.client = defaultClient()
	}
	if cfg.now == nil {
		cfg.now = nowUTC
	}
	e := &Engine{
		entries:    map[string]*entry{},
		store:      cfg.store,
		configs:    cfg.configs,
		candidates: cfg.candidates,
		client:     cfg.client,
		now:        cfg.now,
	}
	for _, p := range cfg.profiles {
		_ = e.Register(p)
	}
	e.restoreConfigs()
	e.restoreCredentialMetadata()
	e.ready = true
	return e
}

// restoreConfigs reapplies saved endpoint/model settings without contacting any
// provider. The connection itself is still unproven until Connect runs.
func (e *Engine) restoreConfigs() {
	if e.configs == nil {
		return
	}
	saved, err := e.configs.Load()
	if err != nil {
		return
	}
	for id, cfg := range saved {
		ent, lookupErr := e.lookup(id)
		if lookupErr != nil {
			continue
		}
		ent.mu.Lock()
		p := &ent.profile
		if p.State == StateUnsupported {
			ent.mu.Unlock()
			continue
		}
		if cfg.Name != "" {
			p.Name = cfg.Name
		}
		if cfg.Endpoint != "" {
			p.Endpoint = cfg.Endpoint
		}
		if cfg.Model != "" {
			p.Model = cfg.Model
		}
		if cfg.APIVersion != "" {
			p.APIVersion = cfg.APIVersion
		}
		if cfg.Region != "" {
			p.Region = cfg.Region
		}
		if cfg.Priority != nil {
			p.Priority = *cfg.Priority
		}
		if p.Endpoint != "" && (p.State == StateUnavailable || p.State == StateDiscovered) {
			p.State = StateDiscovered
			p.StateReason = "saved configuration restored; connect to establish a real connection"
		}
		ent.mu.Unlock()
	}
}

// persistConfigs writes the current non-secret settings. Called after a user
// change, never during construction.
func (e *Engine) persistConfigs() {
	if e.configs == nil {
		return
	}
	out := map[string]ProfileConfig{}
	for _, p := range e.List() {
		if p.State == StateUnsupported {
			continue
		}
		priority := p.Priority
		out[p.ID] = ProfileConfig{
			Name: p.Name, Endpoint: p.Endpoint, Model: p.Model,
			APIVersion: p.APIVersion, Region: p.Region, Priority: &priority,
		}
	}
	_ = e.configs.Save(out)
}

// restoreCredentialMetadata makes saved configurations visible after a restart
// without contacting any provider.
func (e *Engine) restoreCredentialMetadata() {
	if e.store == nil {
		return
	}
	lister, ok := e.store.(interface {
		IDs() ([]string, error)
	})
	if !ok {
		return
	}
	ids, err := lister.IDs()
	if err != nil {
		return
	}
	for _, id := range ids {
		cred, found, loadErr := e.store.Load(id)
		if loadErr != nil || !found {
			continue
		}
		ent, lookupErr := e.lookup(id)
		if lookupErr != nil {
			continue
		}
		ent.mu.Lock()
		ent.cred = cred.Clone()
		ent.profile.Credential = credentialStatus(&cred)
		if ent.profile.State == StateAuthRequired {
			ent.profile.State = StateDiscovered
			ent.profile.StateReason = "stored credentials loaded; connect to establish a real connection"
		}
		ent.mu.Unlock()
	}
}

// Register adds or replaces a profile.
func (e *Engine) Register(p Profile) error {
	if !profileIDPattern.MatchString(p.ID) {
		return fmt.Errorf("%w: profile id %q must match %s", ErrInvalidRequest, p.ID, profileIDPattern)
	}
	if p.Name == "" {
		p.Name = p.ID
	}
	if p.Transport == "" {
		p.Transport = transportFor(p)
	}
	if p.State == "" {
		switch {
		case p.Protocol == ProtocolUnsupported:
			p.State = StateUnsupported
		case strings.TrimSpace(p.Endpoint) == "":
			p.State = StateUnavailable
			p.StateReason = "endpoint not configured"
		default:
			p.State = StateDiscovered
		}
	}
	if p.Protocol == ProtocolUnsupported && p.StateReason == "" {
		p.StateReason = "no documented programmatic inference interface is available"
	}

	ent := &entry{profile: cloneProfile(p), adapter: adapterFor(p, e.client)}

	e.mu.Lock()
	if _, exists := e.entries[p.ID]; !exists {
		e.order = append(e.order, p.ID)
	}
	e.entries[p.ID] = ent
	persist := e.ready
	e.mu.Unlock()

	if persist {
		e.persistConfigs()
	}
	return nil
}

func transportFor(p Profile) string {
	switch p.Kind {
	case KindLocalRuntime:
		return "loopback-http"
	case KindSelfHosted, KindEnterprisePlatform, KindAPIProvider, KindOAuth:
		return "https"
	case KindMCP, KindA2A:
		return "http-jsonrpc"
	case KindNativeApp, KindBrowserIntegration:
		return "none"
	default:
		return "http"
	}
}

func (e *Engine) lookup(id string) (*entry, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	ent, ok := e.entries[id]
	if !ok {
		return nil, fmt.Errorf("%w: unknown profile %q", ErrInvalidRequest, id)
	}
	return ent, nil
}

// List returns a snapshot of every profile.
func (e *Engine) List() []Profile {
	e.mu.RLock()
	entries := make([]*entry, 0, len(e.order))
	for _, id := range e.order {
		if ent, ok := e.entries[id]; ok {
			entries = append(entries, ent)
		}
	}
	e.mu.RUnlock()

	out := make([]Profile, 0, len(entries))
	for _, ent := range entries {
		ent.mu.Lock()
		out = append(out, cloneProfile(ent.profile))
		ent.mu.Unlock()
	}
	return out
}

// Get returns one profile snapshot.
func (e *Engine) Get(id string) (Profile, error) {
	ent, err := e.lookup(id)
	if err != nil {
		return Profile{}, err
	}
	ent.mu.Lock()
	defer ent.mu.Unlock()
	return cloneProfile(ent.profile), nil
}

// Connect performs a real authentication and discovery round trip. It only
// marks the profile CONNECTED when the endpoint answered successfully.
func (e *Engine) Connect(ctx context.Context, id string) (Profile, error) {
	ent, err := e.lookup(id)
	if err != nil {
		return Profile{}, err
	}
	ent.mu.Lock()
	defer ent.mu.Unlock()
	return e.connectLocked(ctx, ent)
}

func (e *Engine) connectLocked(ctx context.Context, ent *entry) (Profile, error) {
	p := &ent.profile

	if p.State == StateUnsupported || p.Protocol == ProtocolUnsupported {
		return cloneProfile(*p), fmt.Errorf("%w: %s", ErrUnsupported, p.StateReason)
	}
	if strings.TrimSpace(p.Endpoint) == "" {
		err := fmt.Errorf("%w: profile %q has no endpoint", ErrEndpointMissing, p.ID)
		e.fail(p, err, nil)
		return cloneProfile(*p), redactErr(err, nil)
	}

	cred, _ := e.credentialFor(ent)
	if p.RequiresCredentials && (cred == nil || len(cred.Values) == 0) {
		if CanTransition(p.State, StateAuthRequired) {
			p.State = StateAuthRequired
			p.LastCheckedAt = timePtr(e.now())
			p.StateReason = "waiting for user-supplied " + joinAuth(p.AuthMethods)
		}
		return cloneProfile(*p), fmt.Errorf("%w: profile %q needs %s", ErrCredentialsRequired, p.ID, joinAuth(p.AuthMethods))
	}

	// Re-authenticating a live profile is a legal refresh, but it must pass
	// through AUTH_REQUIRED rather than jumping backwards from VERIFIED.
	if !CanTransition(p.State, StateAuthenticating) && CanTransition(p.State, StateAuthRequired) {
		p.State = StateAuthRequired
	}
	if !CanTransition(p.State, StateAuthenticating) {
		err := fmt.Errorf("%w: profile %q cannot authenticate from state %s", ErrInvalidRequest, p.ID, p.State)
		e.fail(p, err, cred)
		return cloneProfile(*p), err
	}

	p.State = StateAuthenticating
	p.LastCheckedAt = timePtr(e.now())
	p.StateReason = "authenticating"

	derived, err := ent.adapter.Prepare(ctx, p, cred)
	if err != nil {
		e.fail(p, err, cred)
		return cloneProfile(*p), redactErr(err, cred)
	}
	if derived != nil {
		ent.cred = derived
	} else {
		ent.cred = cred
	}

	discovery, err := ent.adapter.Probe(ctx, p, ent.cred)
	if err != nil {
		e.fail(p, err, ent.cred)
		return cloneProfile(*p), redactErr(err, ent.cred)
	}
	applyDiscovery(p, discovery)

	p.State = StateConnected
	p.LastError = ""
	p.ConsecutiveFailures = 0
	p.LastCheckedAt = timePtr(e.now())
	p.StateReason = "connected to " + hostOf(p.Endpoint)
	return cloneProfile(*p), nil
}

// Verify exercises the profile's declared capabilities with real requests.
func (e *Engine) Verify(ctx context.Context, id string) (Profile, error) {
	ent, err := e.lookup(id)
	if err != nil {
		return Profile{}, err
	}
	ent.mu.Lock()
	defer ent.mu.Unlock()

	p := &ent.profile
	if p.State != StateConnected && p.State != StateVerified && p.State != StateDegraded {
		return cloneProfile(*p), fmt.Errorf("%w: profile %q is %s; connect first", ErrNotConnected, p.ID, p.State)
	}
	cred, _ := e.credentialFor(ent)
	if cred == nil {
		cred = ent.cred
	}

	ver, err := ent.adapter.Verify(ctx, p, cred)
	if err != nil {
		e.fail(p, err, cred)
		return cloneProfile(*p), redactErr(err, cred)
	}
	if ver == nil {
		ver = &Verification{Tested: []string{}}
	}
	ver.At = e.now()
	ver.ContextWindow = p.Capabilities.ContextWindow
	p.Verification = ver
	p.LastVerifiedAt = timePtr(ver.At)
	p.LastError = ""
	p.ConsecutiveFailures = 0
	p.State = StateVerified

	if len(ver.Failed) > 0 {
		p.StateReason = "verified with reduced capability: " + strings.Join(ver.Failed, ", ") + " failed"
	} else {
		p.StateReason = "declared capabilities verified against the live endpoint"
	}
	return cloneProfile(*p), nil
}

// Execute sends one request to a specific profile. It refuses profiles that are
// not connected, so a failed connection can never look like a completion.
func (e *Engine) Execute(ctx context.Context, id string, req Request) (*Result, error) {
	ent, err := e.lookup(id)
	if err != nil {
		return nil, err
	}

	ent.mu.Lock()
	p := cloneProfile(ent.profile)
	if p.State != StateConnected && p.State != StateVerified && p.State != StateDegraded {
		state, reason := p.State, p.StateReason
		ent.mu.Unlock()
		return nil, fmt.Errorf("%w: profile %q is %s (%s)", ErrNotConnected, id, state, reason)
	}
	cred, _ := e.credentialFor(ent)
	adapter := ent.adapter
	ent.mu.Unlock()

	start := e.now()
	resp, execErr := adapter.Execute(ctx, &p, cred, req)
	elapsed := e.now().Sub(start).Milliseconds()

	ent.mu.Lock()
	defer ent.mu.Unlock()
	if execErr != nil {
		e.fail(&ent.profile, execErr, cred)
		return nil, redactErr(execErr, cred)
	}
	resp.LatencyMS = elapsed
	if ent.profile.State == StateDegraded {
		ent.profile.State = StateConnected
		ent.profile.StateReason = "recovered after a successful request"
	}
	ent.profile.LastError = ""
	ent.profile.ConsecutiveFailures = 0
	ent.profile.LastCheckedAt = timePtr(e.now())
	snapshot := cloneProfile(ent.profile)

	return &Result{ProfileID: id, State: snapshot.State, Response: resp, Verification: snapshot.Verification}, nil
}

// Stream sends a streaming request, emitting each delta.
func (e *Engine) Stream(ctx context.Context, id string, req Request, emit func(Delta) error) error {
	ent, err := e.lookup(id)
	if err != nil {
		return err
	}
	ent.mu.Lock()
	p := cloneProfile(ent.profile)
	if p.State != StateConnected && p.State != StateVerified && p.State != StateDegraded {
		state := p.State
		ent.mu.Unlock()
		return fmt.Errorf("%w: profile %q is %s", ErrNotConnected, id, state)
	}
	cred, _ := e.credentialFor(ent)
	adapter := ent.adapter
	ent.mu.Unlock()

	streamErr := adapter.Stream(ctx, &p, cred, req, emit)
	if streamErr != nil {
		ent.mu.Lock()
		e.fail(&ent.profile, streamErr, cred)
		ent.mu.Unlock()
		return redactErr(streamErr, cred)
	}
	return nil
}

// CallTool invokes a tool on a connection that exposes tools (MCP servers).
func (e *Engine) CallTool(ctx context.Context, id, tool string, args map[string]any) (*ToolResult, error) {
	ent, err := e.lookup(id)
	if err != nil {
		return nil, err
	}
	ent.mu.Lock()
	p := cloneProfile(ent.profile)
	caller, ok := ent.adapter.(ToolCaller)
	if !ok {
		ent.mu.Unlock()
		return nil, fmt.Errorf("%w: profile %q does not expose tools", ErrUnsupported, id)
	}
	if p.State != StateConnected && p.State != StateVerified && p.State != StateDegraded {
		state := p.State
		ent.mu.Unlock()
		return nil, fmt.Errorf("%w: profile %q is %s", ErrNotConnected, id, state)
	}
	cred, _ := e.credentialFor(ent)
	ent.mu.Unlock()

	result, callErr := caller.CallTool(ctx, &p, cred, tool, args)
	if callErr != nil {
		ent.mu.Lock()
		e.fail(&ent.profile, callErr, cred)
		ent.mu.Unlock()
		return nil, redactErr(callErr, cred)
	}
	return result, nil
}

// Route selects the best verified profile that can serve the request, falling
// back to connected profiles in priority order.
func (e *Engine) Route(ctx context.Context, req Request) (*Result, error) {
	if strings.TrimSpace(req.Profile) != "" {
		return e.Execute(ctx, req.Profile, req)
	}
	reqs := req.Requirements

	type candidate struct {
		id       string
		state    State
		priority int
		latency  int64
	}
	var candidates []candidate

	for _, p := range e.List() {
		if !matchesRequirements(p, reqs) {
			continue
		}
		latency := int64(0)
		if p.Verification != nil {
			latency = p.Verification.LatencyMS
		}
		candidates = append(candidates, candidate{id: p.ID, state: p.State, priority: p.Priority, latency: latency})
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		ri, rj := rank(candidates[i].state), rank(candidates[j].state)
		if ri != rj {
			return ri < rj
		}
		if candidates[i].priority != candidates[j].priority {
			return candidates[i].priority < candidates[j].priority
		}
		return candidates[i].latency < candidates[j].latency
	})

	if len(candidates) == 0 {
		return nil, fmt.Errorf("%w: no connected profile satisfies the request", ErrNotConnected)
	}

	var failures []string
	for _, cand := range candidates {
		result, err := e.Execute(ctx, cand.id, req)
		if err == nil {
			return result, nil
		}
		failures = append(failures, fmt.Sprintf("%s: %v", cand.id, err))
	}
	return nil, fmt.Errorf("%w: every candidate failed (%s)", ErrUnavailable, strings.Join(failures, "; "))
}

func rank(s State) int {
	switch s {
	case StateVerified:
		return 0
	case StateConnected:
		return 1
	default:
		return 2
	}
}

func profileOffersModel(p Profile, model string) bool {
	if p.Model == model {
		return true
	}
	for _, m := range p.Models {
		if m == model {
			return true
		}
	}
	return false
}

// SetCredentials stores user-supplied credentials and immediately attempts a
// real connection. Secrets are written only to the encrypted store.
func (e *Engine) SetCredentials(ctx context.Context, id string, values map[string]string) (Profile, error) {
	ent, err := e.lookup(id)
	if err != nil {
		return Profile{}, err
	}

	ent.mu.Lock()
	if ent.profile.State == StateUnsupported || ent.profile.Protocol == ProtocolUnsupported {
		reason := ent.profile.StateReason
		ent.mu.Unlock()
		return Profile{}, fmt.Errorf("%w: %s", ErrUnsupported, reason)
	}
	ent.mu.Unlock()

	clean := make(map[string]string, len(values))
	for k, v := range values {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" || v == "" {
			continue
		}
		clean[k] = v
	}
	cred := Credential{ProfileID: id, Values: clean, UpdatedAt: e.now()}
	if err := ValidateCredential(cred); err != nil {
		return Profile{}, err
	}
	if e.store != nil {
		if err := e.store.Save(cred); err != nil {
			return Profile{}, fmt.Errorf("store credentials: %w", err)
		}
	}

	ent.mu.Lock()
	ent.cred = cred.Clone()
	ent.profile.Credential = credentialStatus(&cred)
	if ent.profile.State != StateAuthRequired && CanTransition(ent.profile.State, StateAuthRequired) {
		ent.profile.State = StateAuthRequired
	}
	ent.profile.StateReason = "credentials received; connecting"
	ent.profile.LastError = ""
	ent.mu.Unlock()

	return e.Connect(ctx, id)
}

// DeleteCredentials removes stored secrets for a profile.
func (e *Engine) DeleteCredentials(id string) (Profile, error) {
	ent, err := e.lookup(id)
	if err != nil {
		return Profile{}, err
	}
	if e.store != nil {
		if err := e.store.Delete(id); err != nil {
			return Profile{}, err
		}
	}
	ent.mu.Lock()
	ent.cred = nil
	ent.profile.Credential = CredentialStatus{}
	ent.profile.Verification = nil
	ent.profile.LastVerifiedAt = nil
	if ent.profile.RequiresCredentials {
		if CanTransition(ent.profile.State, StateAuthRequired) {
			ent.profile.State = StateAuthRequired
		}
		ent.profile.StateReason = "credentials removed"
	} else if CanTransition(ent.profile.State, StateDiscovered) {
		ent.profile.State = StateDiscovered
		ent.profile.StateReason = "credentials removed"
	}
	ent.mu.Unlock()
	return e.Get(id)
}

// ProfileConfig is the non-secret, user-editable part of a profile.
type ProfileConfig struct {
	Name       string `json:"name,omitempty"`
	Endpoint   string `json:"endpoint,omitempty"`
	Model      string `json:"model,omitempty"`
	APIVersion string `json:"api_version,omitempty"`
	Region     string `json:"region,omitempty"`
	Priority   *int   `json:"priority,omitempty"`
}

// Configure updates endpoint and model, resetting verification because the
// target changed.
func (e *Engine) Configure(id string, cfg ProfileConfig) (Profile, error) {
	ent, err := e.lookup(id)
	if err != nil {
		return Profile{}, err
	}
	ent.mu.Lock()

	// Unlock before returning so persisting the change (which takes the engine
	// lock and snapshots every entry) cannot deadlock.
	fail := func(cause error) (Profile, error) {
		snapshot := cloneProfile(ent.profile)
		ent.mu.Unlock()
		return snapshot, cause
	}

	p := &ent.profile
	if p.State == StateUnsupported {
		return fail(fmt.Errorf("%w: %s", ErrUnsupported, p.StateReason))
	}
	if strings.TrimSpace(cfg.Name) != "" {
		p.Name = strings.TrimSpace(cfg.Name)
	}
	if endpoint := strings.TrimSpace(cfg.Endpoint); endpoint != "" {
		parsed, parseErr := url.Parse(endpoint)
		if parseErr != nil || parsed.Scheme == "" || parsed.Host == "" {
			return fail(fmt.Errorf("%w: endpoint must be an absolute http(s) URL", ErrInvalidRequest))
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return fail(fmt.Errorf("%w: endpoint scheme %q is not supported", ErrInvalidRequest, parsed.Scheme))
		}
		p.Endpoint = endpoint
	}
	if strings.TrimSpace(cfg.Model) != "" {
		p.Model = strings.TrimSpace(cfg.Model)
	}
	if strings.TrimSpace(cfg.APIVersion) != "" {
		p.APIVersion = strings.TrimSpace(cfg.APIVersion)
	}
	if strings.TrimSpace(cfg.Region) != "" {
		p.Region = strings.TrimSpace(cfg.Region)
	}
	if cfg.Priority != nil {
		p.Priority = *cfg.Priority
	}

	p.Verification = nil
	p.LastVerifiedAt = nil
	p.LastError = ""
	if strings.TrimSpace(p.Endpoint) == "" {
		p.State = StateUnavailable
		p.StateReason = "endpoint not configured"
	} else if p.State != StateAuthRequired && p.State != StateConnected && p.State != StateVerified {
		p.State = StateDiscovered
		p.StateReason = "configuration changed; connect to verify"
	}

	result := cloneProfile(*p)
	ent.mu.Unlock()
	e.persistConfigs()
	return result, nil
}

// ReconnectResult reports one recovery attempt.
type ReconnectResult struct {
	ProfileID string `json:"profile_id"`
	From      State  `json:"from_state"`
	To        State  `json:"to_state"`
	Error     string `json:"error,omitempty"`
}

// Reconnect retries every profile that failed for a transport reason. It never
// retries AUTH_FAILED or PERMISSION_DENIED profiles: those need a new credential
// from the user, and retrying would only burn requests.
func (e *Engine) Reconnect(ctx context.Context) []ReconnectResult {
	var results []ReconnectResult
	for _, p := range e.List() {
		if p.State != StateUnavailable && p.State != StateDegraded {
			continue
		}
		if strings.TrimSpace(p.Endpoint) == "" {
			continue
		}
		updated, err := e.Connect(ctx, p.ID)
		res := ReconnectResult{ProfileID: p.ID, From: p.State, To: updated.State}
		if err != nil {
			res.Error = Redact(err.Error())
		}
		results = append(results, res)
	}
	return results
}

// Health summarises the network without contacting anything.
func (e *Engine) Health() HealthReport {
	profiles := e.List()
	report := HealthReport{
		Total:     len(profiles),
		ByState:   map[State]int{},
		Profiles:  profiles,
		CheckedAt: e.now(),
	}
	for _, p := range profiles {
		report.ByState[p.State]++
		if p.State == StateVerified || p.State == StateConnected {
			report.Ready++
		}
	}
	return report
}

func (e *Engine) credentialFor(ent *entry) (*Credential, bool) {
	if ent.cred != nil {
		return ent.cred.Clone(), true
	}
	if e.store == nil {
		return nil, false
	}
	cred, found, err := e.store.Load(ent.profile.ID)
	if err != nil || !found {
		return nil, false
	}
	ent.cred = cred.Clone()
	return ent.cred.Clone(), true
}

func (e *Engine) fail(p *Profile, err error, cred *Credential) {
	secrets := []string{}
	if cred != nil {
		secrets = append(secrets, cred.SecretValues()...)
	}
	message := Redact(err.Error(), secrets...)
	target := StateForError(err, p.State)
	p.LastError = message
	p.LastCheckedAt = timePtr(e.now())
	if target != p.State && CanTransition(p.State, target) {
		p.State = target
	}
	// Three consecutive transport failures turn a working connection into a
	// DEGRADED one, so routing stops preferring it until a request succeeds.
	p.ConsecutiveFailures++
	if p.ConsecutiveFailures >= 3 && (p.State == StateConnected || p.State == StateVerified) {
		p.State = StateDegraded
	}
	p.StateReason = message
}

// redactedError keeps the error kind while hiding any credential the endpoint
// echoed back in its response body.
type redactedError struct {
	msg  string
	kind error
}

func (r *redactedError) Error() string { return r.msg }
func (r *redactedError) Unwrap() error { return r.kind }

func redactErr(err error, cred *Credential) error {
	if err == nil {
		return nil
	}
	var secrets []string
	if cred != nil {
		secrets = cred.SecretValues()
	}
	if len(secrets) == 0 {
		return err
	}
	message := Redact(err.Error(), secrets...)
	if message == err.Error() {
		return err
	}
	return &redactedError{msg: message, kind: err}
}

func credentialStatus(cred *Credential) CredentialStatus {
	if cred == nil {
		return CredentialStatus{}
	}
	fields := make([]string, 0, len(cred.Values))
	for k := range cred.Values {
		fields = append(fields, k)
	}
	sort.Strings(fields)
	updated := cred.UpdatedAt
	return CredentialStatus{
		Configured:  len(cred.Values) > 0,
		Fields:      fields,
		Fingerprint: cred.Fingerprint(),
		UpdatedAt:   &updated,
	}
}

func applyDiscovery(p *Profile, d *Discovery) {
	if d == nil {
		return
	}
	if len(d.Models) > 0 {
		p.Models = append([]string(nil), d.Models...)
		if strings.TrimSpace(p.Model) == "" {
			p.Model = d.Models[0]
		}
	}
	if len(d.Tools) > 0 {
		p.Tools = append([]string(nil), d.Tools...)
		p.Capabilities.ToolCalling = true
	}
	if d.AgentCard != nil {
		card := *d.AgentCard
		p.AgentCard = &card
		if card.Name != "" && p.Provider == "" {
			p.Provider = card.Name
		}
	}
	if d.Capabilities != nil {
		if d.Capabilities.ContextWindow > 0 {
			p.Capabilities.ContextWindow = d.Capabilities.ContextWindow
		}
		if d.Capabilities.Streaming {
			p.Capabilities.Streaming = true
		}
		if d.Capabilities.ToolCalling {
			p.Capabilities.ToolCalling = true
		}
	}
}

func cloneProfile(p Profile) Profile {
	out := p
	out.AuthMethods = append([]AuthMethod(nil), p.AuthMethods...)
	out.Scopes = append([]string(nil), p.Scopes...)
	out.Models = append([]string(nil), p.Models...)
	out.Tools = append([]string(nil), p.Tools...)
	out.DocumentedLimits = append([]string(nil), p.DocumentedLimits...)
	if p.Verification != nil {
		ver := *p.Verification
		ver.Tested = append([]string(nil), p.Verification.Tested...)
		ver.Failed = append([]string(nil), p.Verification.Failed...)
		out.Verification = &ver
	}
	if p.AgentCard != nil {
		card := *p.AgentCard
		card.Skills = append([]string(nil), p.AgentCard.Skills...)
		out.AgentCard = &card
	}
	if p.Credential.UpdatedAt != nil {
		t := *p.Credential.UpdatedAt
		out.Credential.UpdatedAt = &t
	}
	if p.LastCheckedAt != nil {
		t := *p.LastCheckedAt
		out.LastCheckedAt = &t
	}
	if p.LastVerifiedAt != nil {
		t := *p.LastVerifiedAt
		out.LastVerifiedAt = &t
	}
	return out
}

func hostOf(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return endpoint
	}
	return u.Host
}

func timePtr(t time.Time) *time.Time { return &t }

func nowUTC() time.Time { return time.Now().UTC() }
