package partnership

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// state is the complete partnership record set. It is stored as one encrypted
// document because the working set is small (hundreds of records) and a single
// atomic write keeps cross-record invariants intact.
type state struct {
	Version       int                     `json:"version"`
	Opportunities []Opportunity           `json:"opportunities"`
	Drafts        []Draft                 `json:"drafts"`
	Accounts      map[string]EmailAccount `json:"accounts"`
	Suppressions  []Suppression           `json:"suppressions"`
	Audit         []AuditEntry            `json:"audit"`

	// Business-development layer. These fields are additive: an existing store
	// written before this layer simply loads with them empty, so no migration
	// and no rewrite of saved records is needed.
	Thesis    *Thesis       `json:"thesis,omitempty"`
	Deals     []Deal        `json:"deals,omitempty"`
	Proposals []Proposal    `json:"proposals,omitempty"`
	Campaigns []Campaign    `json:"campaigns,omitempty"`
	Raise     *RaiseProfile `json:"raise,omitempty"`

	// Growth layer: negotiations and attributed market observations. Optional,
	// so a store written by an earlier checkpoint still loads.
	Negotiations []Negotiation  `json:"negotiations,omitempty"`
	Signals      []MarketSignal `json:"signals,omitempty"`
}

// Store persists partnership records. Update is transactional: if fn returns an
// error nothing is written.
type Store interface {
	Snapshot() (*state, error)
	Update(fn func(*state) error) error
}

func emptyState() *state {
	return &state{Version: 1, Accounts: map[string]EmailAccount{}}
}

func cloneState(in *state) *state {
	if in == nil {
		return emptyState()
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return emptyState()
	}
	out := emptyState()
	if err := json.Unmarshal(raw, out); err != nil {
		return emptyState()
	}
	if out.Accounts == nil {
		out.Accounts = map[string]EmailAccount{}
	}
	return out
}

// MemStore is the in-memory store used by tests.
type MemStore struct {
	mu   sync.Mutex
	data *state
}

// NewMemStore returns an empty in-memory store.
func NewMemStore() *MemStore { return &MemStore{data: emptyState()} }

func (m *MemStore) Snapshot() (*state, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneState(m.data), nil
}

func (m *MemStore) Update(fn func(*state) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := cloneState(m.data)
	if err := fn(next); err != nil {
		return err
	}
	m.data = next
	return nil
}

type envelope struct {
	Version int    `json:"version"`
	Cipher  string `json:"cipher"`
	Data    string `json:"data"`
}

const storeAAD = "cos-isi-partnership-store-v1"

// EncryptedStore is an AES-256-GCM encrypted document store. Contacts, notes and
// provider tokens are personal data, so the file is never written in clear.
type EncryptedStore struct {
	mu   sync.Mutex
	path string
	aead cipher.AEAD
	key  []byte
}

// NewEncryptedStore creates (or opens) a store at path with a 32-byte key.
func NewEncryptedStore(path string, key []byte) (*EncryptedStore, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("partnership store key must be 32 bytes, got %d", len(key))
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
			return nil, fmt.Errorf("create partnership directory: %w", err)
		}
	}
	store := &EncryptedStore{path: path, aead: aead, key: append([]byte(nil), key...)}
	// Load once so a wrong key or a corrupt file fails at startup, not after the
	// first write (which would otherwise overwrite the existing records).
	if _, err := store.load(); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *EncryptedStore) load() (*state, error) {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return emptyState(), nil
	}
	if err != nil {
		return nil, err
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("partnership store is not valid JSON: %w", err)
	}
	if env.Cipher != "aes-256-gcm" {
		return nil, fmt.Errorf("unsupported partnership store cipher %q", env.Cipher)
	}
	blob, err := base64.StdEncoding.DecodeString(env.Data)
	if err != nil {
		return nil, err
	}
	if len(blob) < 12 {
		return nil, errors.New("partnership store is truncated")
	}
	plain, err := s.aead.Open(nil, blob[:12], blob[12:], []byte(storeAAD))
	if err != nil {
		return nil, errors.New("partnership store could not be decrypted (wrong master key or corrupt file)")
	}
	out := emptyState()
	if err := json.Unmarshal(plain, out); err != nil {
		return nil, err
	}
	if out.Accounts == nil {
		out.Accounts = map[string]EmailAccount{}
	}
	return out, nil
}

func (s *EncryptedStore) save(data *state) error {
	plain, err := json.Marshal(data)
	if err != nil {
		return err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := s.aead.Seal(nil, nonce, plain, []byte(storeAAD))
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

func (s *EncryptedStore) Snapshot() (*state, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.load()
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (s *EncryptedStore) Update(fn func(*state) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.load()
	if err != nil {
		return err
	}
	next := cloneState(current)
	if err := fn(next); err != nil {
		return err
	}
	return s.save(next)
}
