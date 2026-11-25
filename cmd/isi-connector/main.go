// Command isi-connector exposes the ISI Universal AI Connection Engine over a
// loopback HTTP API. The operator console talks to it server-side; browser
// bundles never receive credentials and never call a provider directly.
//
// It fails closed: without ISI_CONNECTOR_TOKEN (16+ bytes) and a usable master
// key, it refuses to start.
package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"COS-Cybersecurity/runtime/aiconnect"
	assistantruntime "COS-Cybersecurity/runtime/assistant"
	avatarruntime "COS-Cybersecurity/runtime/avatar"
	"COS-Cybersecurity/runtime/identity"
	"COS-Cybersecurity/runtime/partnership"
	"COS-Cybersecurity/runtime/toolfabric"
)

const minTokenBytes = 16

type server struct {
	engine             *aiconnect.Engine
	outreach           *partnership.Service
	outreachErr        error
	workspaces         *partnership.WorkspaceRegistry
	workspacesErr      error
	identity           *identity.Service
	identityErr        error
	assistant          *assistantruntime.Registry
	assistantErr       error
	assistantDir       string
	avatar             *avatarruntime.Registry
	avatarErr          error
	avatarDir          string
	tools              *toolfabric.Registry
	toolsErr           error
	toolsDir           string
	requireSession     bool
	token              string
	masterKey          []byte
	credentialsPath    string
	partnershipPath    string
	identityPath       string
	workspaceDir       string
	workspaceIndexPath string
}

func main() {
	token := strings.TrimSpace(os.Getenv("ISI_CONNECTOR_TOKEN"))
	if len(token) < minTokenBytes {
		log.Fatalf("Fatal: ISI_CONNECTOR_TOKEN must be set and at least %d bytes; refusing to start an unauthenticated connector", minTokenBytes)
	}

	keyPath := envOr("ISI_KEY_FILE", filepath.Join("data", "cos-master.key"))
	key, err := aiconnect.LoadOrCreateMasterKey(os.Getenv("ISI_MASTER_KEY"), keyPath)
	if err != nil {
		log.Fatalf("Fatal: cannot load credential master key: %v", err)
	}

	storePath := envOr("ISI_CREDENTIAL_STORE", filepath.Join("data", "credentials.enc.json"))
	store, err := aiconnect.NewFileStore(storePath, key)
	if err != nil {
		log.Fatalf("Fatal: cannot open encrypted credential store: %v", err)
	}

	configPath := envOr("ISI_PROFILE_CONFIG", filepath.Join("data", "profiles.json"))
	configs, err := aiconnect.NewFileConfigStore(configPath)
	if err != nil {
		log.Fatalf("Fatal: cannot open profile configuration file: %v", err)
	}

	engine := aiconnect.NewEngine(aiconnect.WithStore(store), aiconnect.WithConfigStore(configs))

	// The partnership module is mounted on the same connector. A corrupt or
	// unreadable store disables only this module: the AI connections keep working
	// and the partnership routes answer 503 with the real reason instead of
	// silently losing records.
	partnershipPath := envOr("ISI_PARTNERSHIP_STORE", filepath.Join("data", "partnership.enc.json"))
	var (
		outreach    *partnership.Service
		outreachErr error
	)
	outreachStore, storeErr := partnership.NewEncryptedStore(partnershipPath, key)
	if storeErr != nil {
		outreachErr = storeErr
		log.Printf("Warning: partnership module disabled: %v", storeErr)
	} else {
		outreach = partnership.NewService(
			partnership.WithStore(outreachStore),
			partnership.WithReasoner(partnership.NewEngineReasoner(engine)),
		)
	}

	// Workspaces give each business its own encrypted record file, mailbox
	// authorizations and audit trail. A broken workspace index disables the
	// tenant API only; the default workspace keeps working.
	workspaceDir := envOr("ISI_WORKSPACE_DIR", filepath.Join("data", "workspaces"))
	workspaceIndexPath := envOr("ISI_WORKSPACE_INDEX", filepath.Join("data", "workspaces.enc.json"))
	workspaces, workspacesErr := partnership.NewWorkspaceRegistry(
		workspaceIndexPath, workspaceDir, partnershipPath, key,
		partnership.WorkspaceOptions{Reasoner: partnership.NewEngineReasoner(engine)},
	)
	if workspacesErr != nil {
		log.Printf("Warning: workspace registry disabled: %v", workspacesErr)
		workspaces = nil
	}

	// Identity and trust: users, revocable sessions, workspace memberships. The
	// business modules keep working when this layer is unavailable, but user
	// authentication says so rather than silently allowing access.
	identityPath := envOr("ISI_IDENTITY_STORE", filepath.Join("data", "identity.enc.json"))
	identityService, identityErr := identity.NewService(identityPath, key, identity.Options{})
	if identityErr != nil {
		log.Printf("Warning: identity layer disabled: %v", identityErr)
		identityService = nil
	}
	requireSession := strings.EqualFold(strings.TrimSpace(os.Getenv("ISI_REQUIRE_SESSION")), "true")
	if identityService != nil {
		if hasUsers, err := identityService.HasUsers(); err == nil && !hasUsers {
			ownerEmail := strings.TrimSpace(os.Getenv("ISI_OWNER_EMAIL"))
			ownerPassword := os.Getenv("ISI_OWNER_PASSWORD")
			if ownerEmail != "" && ownerPassword != "" {
				if _, err := identityService.Bootstrap(ownerEmail, envOr("ISI_OWNER_NAME", "Installation owner"), ownerPassword); err != nil {
					log.Printf("Warning: identity owner bootstrap failed: %v", err)
				} else {
					log.Printf("Identity: created the first owner for %s", ownerEmail)
				}
			} else {
				log.Printf("Identity: no users yet; create the first owner with POST /v1/auth/bootstrap or set ISI_OWNER_EMAIL and ISI_OWNER_PASSWORD")
			}
		}
	}

	// Omnibot Buddy conversations live in their own encrypted file per
	// workspace, so assistant history never mixes with business records and a
	// workspace key rotation covers both.
	assistantDir := envOr("ISI_ASSISTANT_DIR", filepath.Join("data", "assistant"))
	assistantRegistry, assistantErr := assistantruntime.NewRegistry(assistantDir, key)
	if assistantErr != nil {
		log.Printf("Warning: assistant store disabled: %v", assistantErr)
		assistantRegistry = nil
	}

	// The 3D companion configuration lives beside the conversations, also per
	// workspace and also encrypted, so a key rotation covers it as well.
	avatarDir := envOr("ISI_AVATAR_DIR", filepath.Join("data", "avatar"))
	avatarRegistry, avatarErr := avatarruntime.NewRegistry(avatarDir, key)
	if avatarErr != nil {
		log.Printf("Warning: avatar store disabled: %v", avatarErr)
		avatarRegistry = nil
	}

	// Tool Fabric is the only place an external service is reached. Secrets live
	// in the workspace's encrypted fabric file and are never returned by the API.
	toolsDir := envOr("ISI_TOOLFABRIC_DIR", filepath.Join("data", "toolfabric"))
	toolsRegistry, toolsErr := toolfabric.NewRegistry(toolsDir, key, toolfabric.Options{
		AllowPrivateHosts: strings.EqualFold(strings.TrimSpace(os.Getenv("ISI_TOOLFABRIC_ALLOW_PRIVATE")), "true"),
	})
	if toolsErr != nil {
		log.Printf("Warning: tool fabric disabled: %v", toolsErr)
		toolsRegistry = nil
	}

	srv := &server{
		engine:             engine,
		outreach:           outreach,
		outreachErr:        outreachErr,
		workspaces:         workspaces,
		workspacesErr:      workspacesErr,
		identity:           identityService,
		identityErr:        identityErr,
		assistant:          assistantRegistry,
		assistantErr:       assistantErr,
		assistantDir:       assistantDir,
		avatar:             avatarRegistry,
		avatarErr:          avatarErr,
		avatarDir:          avatarDir,
		tools:              toolsRegistry,
		toolsErr:           toolsErr,
		toolsDir:           toolsDir,
		requireSession:     requireSession,
		token:              token,
		masterKey:          key,
		credentialsPath:    storePath,
		partnershipPath:    partnershipPath,
		identityPath:       identityPath,
		workspaceDir:       workspaceDir,
		workspaceIndexPath: workspaceIndexPath,
	}

	addr := envOr("ISI_CONNECTOR_ADDR", "127.0.0.1") + ":" + envOr("ISI_CONNECTOR_PORT", "8610")
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	health := engine.Health()
	log.Printf("ISI connector listening on %s (%d profiles, %d ready, credential store %s, config %s, partnership store %s, workspace index %s)",
		addr, health.Total, health.Ready, storePath, configPath, partnershipPath, workspaceIndexPath)

	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("Fatal: connector listener failed: %v", err)
	}
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	mux.HandleFunc("GET /v1/profiles", s.handleListProfiles)
	mux.HandleFunc("POST /v1/profiles", s.handleCreateProfile)
	mux.HandleFunc("GET /v1/profiles/{id}", s.handleGetProfile)
	mux.HandleFunc("PATCH /v1/profiles/{id}", s.handleConfigureProfile)
	mux.HandleFunc("POST /v1/profiles/{id}/credentials", s.handleSetCredentials)
	mux.HandleFunc("DELETE /v1/profiles/{id}/credentials", s.handleDeleteCredentials)
	mux.HandleFunc("POST /v1/profiles/{id}/connect", s.handleConnect)
	mux.HandleFunc("POST /v1/profiles/{id}/verify", s.handleVerify)
	mux.HandleFunc("POST /v1/profiles/{id}/tools/call", s.handleCallTool)
	mux.HandleFunc("POST /v1/execute", s.handleExecute)
	mux.HandleFunc("POST /v1/stream", s.handleStream)
	mux.HandleFunc("POST /v1/reconnect", s.handleReconnect)
	mux.HandleFunc("GET /v1/protocols", s.handleProtocols)
	mux.HandleFunc("POST /v1/discover", s.handleDiscover)
	mux.HandleFunc("POST /v1/orchestrate", s.handleOrchestrate)
	mux.HandleFunc("GET /v1/profiles/{id}/diagnostics", s.handleDiagnostics)
	s.registerPartnership(mux)
	s.registerIdentity(mux)
	s.registerAssistant(mux)
	s.registerAvatar(mux)
	s.registerIntegrations(mux)
	// Identity decides who may call the business modules; the connector token
	// remains the transport credential in front of everything.
	return s.requireToken(s.requireIdentity(mux))
}

func (s *server) requireToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		presented := strings.TrimSpace(r.Header.Get("X-ISI-Token"))
		if presented == "" {
			presented = strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		}
		if presented == "" || subtle.ConstantTimeCompare([]byte(presented), []byte(s.token)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "missing or invalid connector token"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	report := s.engine.Health()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"ready":      report.Ready,
		"total":      report.Total,
		"by_state":   report.ByState,
		"checked_at": report.CheckedAt,
	})
}

func (s *server) handleListProfiles(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"profiles": s.engine.List()})
}

type createProfileRequest struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Kind        aiconnect.Kind         `json:"kind"`
	Protocol    string                 `json:"protocol"`
	Endpoint    string                 `json:"endpoint"`
	Model       string                 `json:"model"`
	AuthMethods []aiconnect.AuthMethod `json:"auth_methods"`
	Requires    *bool                  `json:"requires_credentials"`
	Streaming   bool                   `json:"streaming"`
	Tools       bool                   `json:"tool_calling"`
	ContextSize int                    `json:"context_window"`
}

func (s *server) handleCreateProfile(w http.ResponseWriter, r *http.Request) {
	var req createProfileRequest
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if req.Kind == "" {
		req.Kind = aiconnect.KindSelfHosted
	}
	if req.Protocol == "" {
		req.Protocol = aiconnect.ProtocolOpenAIChat
	}
	requires := req.Protocol != aiconnect.ProtocolOllama
	if req.Requires != nil {
		requires = *req.Requires
	}
	methods := req.AuthMethods
	if len(methods) == 0 {
		if requires {
			methods = []aiconnect.AuthMethod{aiconnect.AuthAPIKey}
		} else {
			methods = []aiconnect.AuthMethod{aiconnect.AuthNone}
		}
	}

	profile := aiconnect.Profile{
		ID:                  req.ID,
		Name:                req.Name,
		Kind:                req.Kind,
		Protocol:            req.Protocol,
		Endpoint:            req.Endpoint,
		Model:               req.Model,
		AuthMethods:         methods,
		RequiresCredentials: requires,
		Capabilities: aiconnect.Capabilities{
			TextGeneration: true,
			Streaming:      req.Streaming,
			ToolCalling:    req.Tools,
			ContextWindow:  req.ContextSize,
		},
	}
	if err := s.engine.Register(profile); err != nil {
		writeError(w, err)
		return
	}
	created, err := s.engine.Get(req.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"profile": created})
}

func (s *server) handleGetProfile(w http.ResponseWriter, r *http.Request) {
	profile, err := s.engine.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": profile})
}

func (s *server) handleConfigureProfile(w http.ResponseWriter, r *http.Request) {
	var cfg aiconnect.ProfileConfig
	if err := decodeJSON(r, &cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	profile, err := s.engine.Configure(r.PathValue("id"), cfg)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": profile})
}

func (s *server) handleSetCredentials(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Values map[string]string `json:"values"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	profile, err := s.engine.SetCredentials(r.Context(), r.PathValue("id"), body.Values)
	if err != nil {
		// The credential is stored even when the connection attempt failed; the
		// response carries the profile so the console can show the real state.
		writeJSON(w, statusFor(err), map[string]any{"error": aiconnect.Redact(err.Error()), "profile": profile})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": profile})
}

func (s *server) handleDeleteCredentials(w http.ResponseWriter, r *http.Request) {
	profile, err := s.engine.DeleteCredentials(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": profile})
}

func (s *server) handleConnect(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	profile, err := s.engine.Connect(ctx, r.PathValue("id"))
	if err != nil {
		writeJSON(w, statusFor(err), map[string]any{"error": aiconnect.Redact(err.Error()), "profile": profile})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": profile})
}

func (s *server) handleVerify(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	profile, err := s.engine.Verify(ctx, r.PathValue("id"))
	if err != nil {
		writeJSON(w, statusFor(err), map[string]any{"error": aiconnect.Redact(err.Error()), "profile": profile})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": profile})
}

func (s *server) handleCallTool(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tool      string         `json:"tool"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	result, err := s.engine.CallTool(ctx, r.PathValue("id"), body.Tool, body.Arguments)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

func (s *server) handleExecute(w http.ResponseWriter, r *http.Request) {
	var req aiconnect.Request
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "prompt is required"})
		return
	}
	if len(req.Prompt) > 16000 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "prompt exceeds 16000 characters"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()

	var result *aiconnect.Result
	var err error
	if strings.TrimSpace(req.Profile) != "" {
		result, err = s.engine.Execute(ctx, req.Profile, req)
	} else {
		result, err = s.engine.Route(ctx, req)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

func (s *server) handleStream(w http.ResponseWriter, r *http.Request) {
	var req aiconnect.Request
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "streaming unsupported by this server"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	enc := json.NewEncoder(w)
	emit := func(delta aiconnect.Delta) error {
		if err := enc.Encode(map[string]any{"delta": delta.Text}); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	target := req.Profile
	if target == "" {
		result, err := s.engine.Route(r.Context(), aiconnect.Request{Prompt: req.Prompt, Requirements: req.Requirements})
		if err != nil {
			_ = enc.Encode(map[string]any{"error": aiconnect.Redact(err.Error())})
			return
		}
		target = result.ProfileID
	}

	if err := s.engine.Stream(r.Context(), target, req, emit); err != nil {
		_ = enc.Encode(map[string]any{"error": aiconnect.Redact(err.Error())})
		return
	}
	_ = enc.Encode(map[string]any{"done": true})
}

func (s *server) handleReconnect(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	results := s.engine.Reconnect(ctx)
	sort.SliceStable(results, func(i, j int) bool { return results[i].ProfileID < results[j].ProfileID })
	writeJSON(w, http.StatusOK, map[string]any{"reconnect": results})
}

func (s *server) handleProtocols(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"protocols": aiconnect.RegisteredProtocols()})
}

func (s *server) handleDiscover(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, map[string]any{"discovered": s.engine.Discover(ctx)})
}

func (s *server) handleOrchestrate(w http.ResponseWriter, r *http.Request) {
	var req aiconnect.OrchestrationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "prompt is required"})
		return
	}
	if len(req.Prompt) > 16000 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "prompt exceeds 16000 characters"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 180*time.Second)
	defer cancel()

	result, err := s.engine.Orchestrate(ctx, req)
	if err != nil {
		writeJSON(w, statusFor(err), map[string]any{
			"error":         aiconnect.Redact(err.Error()),
			"orchestration": result,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"orchestration": result})
}

func (s *server) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	report, err := s.engine.Diagnose(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"diagnostics": report})
}

func decodeJSON(r *http.Request, into any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("invalid JSON body: %v", err)
	}
	return nil
}

func statusFor(err error) int {
	switch {
	case errors.Is(err, aiconnect.ErrInvalidRequest):
		return http.StatusBadRequest
	case errors.Is(err, aiconnect.ErrCredentialsRequired):
		return http.StatusConflict
	case errors.Is(err, aiconnect.ErrAuthFailed):
		return http.StatusUnauthorized
	case errors.Is(err, aiconnect.ErrPermissionDenied):
		return http.StatusForbidden
	case errors.Is(err, aiconnect.ErrNotConnected):
		return http.StatusConflict
	case errors.Is(err, aiconnect.ErrUnsupported):
		return http.StatusUnprocessableEntity
	case errors.Is(err, aiconnect.ErrRateLimited):
		return http.StatusTooManyRequests
	case errors.Is(err, aiconnect.ErrUnavailable), errors.Is(err, aiconnect.ErrEndpointMissing):
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}

func writeError(w http.ResponseWriter, err error) {
	writeJSON(w, statusFor(err), map[string]any{"error": aiconnect.Redact(err.Error())})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
