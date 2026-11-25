package partnership

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// A workspace is one tenant of the partnership module: its own encrypted record
// file, its own mailbox authorizations and its own audit trail. Nothing is
// shared between workspaces except the master key and the process.
//
// Isolation is achieved by giving each workspace a separate store, not by
// filtering one shared document. A bug in a query can therefore not leak
// another tenant's contacts or credentials.

const workspaceIndexAAD = "cos-isi-workspace-index-v1"

// Workspace is the tenant record. The store path is derived from the id, so no
// filesystem layout is exposed over the API.
type Workspace struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	IsDefault bool      `json:"default"`
}

type workspaceIndex struct {
	Version    int         `json:"version"`
	Workspaces []Workspace `json:"workspaces"`
}

// WorkspaceOptions carries the shared dependencies every workspace service
// needs. They are values, not per-tenant state.
type WorkspaceOptions struct {
	Reasoner   Reasoner
	HTTPClient *http.Client
	Fetcher    *Fetcher
	Limits     Limits
	Now        func() time.Time
}

// WorkspaceRegistry owns the tenant list and builds one Service per workspace.
type WorkspaceRegistry struct {
	mu           sync.Mutex
	indexPath    string
	dir          string
	defaultStore string
	key          []byte
	aead         cipher.AEAD
	opts         WorkspaceOptions
	services     map[string]*Service
}

// NewWorkspaceRegistry opens (or creates) the encrypted workspace index. The
// pre-existing partnership store keeps its path and becomes the default
// workspace, so upgrading an installation preserves its saved records.
func NewWorkspaceRegistry(indexPath, workspaceDir, defaultStorePath string, key []byte, opts WorkspaceOptions) (*WorkspaceRegistry, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("workspace index key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(workspaceDir, 0o700); err != nil {
		return nil, fmt.Errorf("create workspace directory: %w", err)
	}
	if dir := filepath.Dir(indexPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create workspace index directory: %w", err)
		}
	}
	registry := &WorkspaceRegistry{
		indexPath:    indexPath,
		dir:          workspaceDir,
		defaultStore: defaultStorePath,
		key:          append([]byte(nil), key...),
		aead:         aead,
		opts:         opts,
		services:     map[string]*Service{},
	}
	// Load once so a wrong key or a corrupt index fails at startup instead of
	// silently starting with no workspaces and overwriting them later.
	if _, err := registry.load(); err != nil {
		return nil, err
	}
	return registry, nil
}

func (r *WorkspaceRegistry) load() (*workspaceIndex, error) {
	raw, err := os.ReadFile(r.indexPath)
	if errors.Is(err, os.ErrNotExist) {
		return &workspaceIndex{Version: 1}, nil
	}
	if err != nil {
		return nil, err
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("workspace index is not valid JSON: %w", err)
	}
	if env.Cipher != "aes-256-gcm" {
		return nil, fmt.Errorf("unsupported workspace index cipher %q", env.Cipher)
	}
	blob, err := base64.StdEncoding.DecodeString(env.Data)
	if err != nil {
		return nil, err
	}
	if len(blob) < 12 {
		return nil, errors.New("workspace index is truncated")
	}
	plain, err := r.aead.Open(nil, blob[:12], blob[12:], []byte(workspaceIndexAAD))
	if err != nil {
		return nil, errors.New("workspace index could not be decrypted (wrong master key or corrupt file)")
	}
	index := &workspaceIndex{Version: 1}
	if err := json.Unmarshal(plain, index); err != nil {
		return nil, err
	}
	return index, nil
}

func (r *WorkspaceRegistry) save(index *workspaceIndex) error {
	plain, err := json.Marshal(index)
	if err != nil {
		return err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := r.aead.Seal(nil, nonce, plain, []byte(workspaceIndexAAD))
	env := envelope{Version: 1, Cipher: "aes-256-gcm", Data: base64.StdEncoding.EncodeToString(append(nonce, sealed...))}
	out, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return err
	}
	tmp := r.indexPath + ".tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.indexPath)
}

func defaultWorkspace() Workspace {
	return Workspace{
		ID:        "default",
		Name:      "Default workspace",
		Slug:      "default",
		CreatedBy: "installation",
		IsDefault: true,
	}
}

// List returns the default workspace followed by every created tenant.
func (r *WorkspaceRegistry) List() ([]Workspace, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	index, err := r.load()
	if err != nil {
		return nil, err
	}
	out := make([]Workspace, 0, len(index.Workspaces)+1)
	out = append(out, defaultWorkspace())
	out = append(out, index.Workspaces...)
	sort.SliceStable(out[1:], func(i, j int) bool { return out[1+i].CreatedAt.Before(out[1+j].CreatedAt) })
	return out, nil
}

// Create adds a tenant with its own encrypted store. The store is opened
// immediately so a permission problem fails here, not on the first request.
func (r *WorkspaceRegistry) Create(name, actor string) (Workspace, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Workspace{}, fmt.Errorf("%w: workspace name is required", ErrInvalidRequest)
	}
	if len(name) > 120 {
		return Workspace{}, fmt.Errorf("%w: workspace name exceeds 120 characters", ErrInvalidRequest)
	}
	now := r.now()
	workspace := Workspace{
		ID:        newID("wsp"),
		Name:      truncate(name, 120),
		Slug:      slugify(name),
		CreatedBy: truncate(firstNonEmpty(strings.TrimSpace(actor), "operator"), 120),
		CreatedAt: now,
	}
	if workspace.Slug == "" {
		workspace.Slug = "workspace"
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	index, err := r.load()
	if err != nil {
		return Workspace{}, err
	}
	if workspace.Slug == "default" {
		return Workspace{}, fmt.Errorf("%w: %q is reserved for the default workspace", ErrInvalidRequest, name)
	}
	for _, existing := range index.Workspaces {
		if strings.EqualFold(existing.Slug, workspace.Slug) {
			return Workspace{}, fmt.Errorf("%w: a workspace with the slug %q already exists", ErrInvalidRequest, workspace.Slug)
		}
	}
	store, err := NewEncryptedStore(r.storePath(workspace.ID), r.key)
	if err != nil {
		return Workspace{}, err
	}
	_ = store // Opening the store is the check; the service opens it again on demand.
	index.Workspaces = append(index.Workspaces, workspace)
	if err := r.save(index); err != nil {
		return Workspace{}, err
	}
	return workspace, nil
}

func (r *WorkspaceRegistry) storePath(id string) string {
	if id == "default" {
		return r.defaultStore
	}
	return filepath.Join(r.dir, id, "partnership.enc.json")
}

func (r *WorkspaceRegistry) now() time.Time {
	if r.opts.Now != nil {
		return r.opts.Now()
	}
	return time.Now().UTC()
}

// Service returns the module bound to one workspace. Services are cached, so
// repeated requests reuse the same in-process state.
func (r *WorkspaceRegistry) Service(id string) (*Service, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		id = "default"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if cached, ok := r.services[id]; ok {
		return cached, nil
	}
	if id != "default" {
		index, err := r.load()
		if err != nil {
			return nil, err
		}
		found := false
		for _, workspace := range index.Workspaces {
			if workspace.ID == id {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("%w: workspace %q", ErrNotFound, id)
		}
	}
	store, err := NewEncryptedStore(r.storePath(id), r.key)
	if err != nil {
		return nil, err
	}
	options := []Option{WithStore(store)}
	if r.opts.Reasoner != nil {
		options = append(options, WithReasoner(r.opts.Reasoner))
	}
	if r.opts.HTTPClient != nil {
		options = append(options, WithHTTPClient(r.opts.HTTPClient))
	}
	if r.opts.Fetcher != nil {
		options = append(options, WithFetcher(r.opts.Fetcher))
	}
	if r.opts.Limits.DailySendLimit > 0 {
		options = append(options, WithLimits(r.opts.Limits))
	}
	if r.opts.Now != nil {
		options = append(options, WithClock(r.opts.Now))
	}
	service := NewService(options...)
	r.services[id] = service
	return service, nil
}

// DefaultService is the service for the pre-existing single-tenant install.
func (r *WorkspaceRegistry) DefaultService() (*Service, error) { return r.Service("default") }

// Rotate re-encrypts one workspace's store under a fresh data key. The cached
// service is dropped so the next request opens the rotated file.
func (r *WorkspaceRegistry) Rotate(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		id = "default"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if id != "default" {
		index, err := r.load()
		if err != nil {
			return err
		}
		found := false
		for _, workspace := range index.Workspaces {
			if workspace.ID == id {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: workspace %q", ErrNotFound, id)
		}
	}
	store, err := NewEncryptedStore(r.storePath(id), r.key)
	if err != nil {
		return err
	}
	if err := store.Rotate(); err != nil {
		return err
	}
	delete(r.services, id)
	return nil
}

// KeyID reports the active data-key fingerprint for one workspace, so rotation
// and key independence are observable without exposing key material.
func (r *WorkspaceRegistry) KeyID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		id = "default"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	store, err := NewEncryptedStore(r.storePath(id), r.key)
	if err != nil {
		return "", err
	}
	return store.KeyID(), nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = nonSlug.ReplaceAllString(value, "-")
	return strings.Trim(value, "-")
}
