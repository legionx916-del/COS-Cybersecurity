package partnership

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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
	// WrappedKey and WrapNonce implement envelope encryption: every store file
	// gets its own random data key, wrapped by the master key. That makes each
	// workspace's data key independent, lets rotation be a single atomic file
	// write, and keeps older files (which have neither field) readable.
	WrappedKey string `json:"wrapped_key,omitempty"`
	WrapNonce  string `json:"wrap_nonce,omitempty"`
}

const (
	storeAAD    = "cos-isi-partnership-store-v1"
	storeKeyAAD = "cos-isi-partnership-store-key-v1"
)

// EncryptedStore is an AES-256-GCM encrypted document store. Contacts, notes and
// provider tokens are personal data, so the file is never written in clear.
//
// Data is encrypted with a per-file data key (DEK); the DEK is wrapped with the
// master key held by the process. A legacy file without a wrapped key is read
// with the master key and migrated on the next write.
type EncryptedStore struct {
	mu     sync.Mutex
	path   string
	master cipher.AEAD
	key    []byte
	dek    []byte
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
	store := &EncryptedStore{path: path, master: aead, key: append([]byte(nil), key...)}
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

	// Wrapped-key envelope: unwrap the per-file data key first.
	if env.WrappedKey != "" {
		wrapped, err := base64.StdEncoding.DecodeString(env.WrappedKey)
		if err != nil {
			return nil, err
		}
		nonce, err := base64.StdEncoding.DecodeString(env.WrapNonce)
		if err != nil {
			return nil, err
		}
		if len(wrapped) < 12 || len(nonce) != 12 {
			return nil, errors.New("partnership store has a malformed wrapped key")
		}
		dek, err := s.master.Open(nil, nonce, wrapped, []byte(storeKeyAAD))
		if err != nil {
			return nil, errors.New("partnership store data key could not be unwrapped (wrong master key or corrupt file)")
		}
		if len(dek) != 32 {
			return nil, errors.New("partnership store data key has the wrong length")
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
			return nil, errors.New("partnership store could not be decrypted (corrupt file)")
		}
		s.dek = append([]byte(nil), dek...)
		out := emptyState()
		if err := json.Unmarshal(plain, out); err != nil {
			return nil, err
		}
		if out.Accounts == nil {
			out.Accounts = map[string]EmailAccount{}
		}
		return out, nil
	}

	// Legacy file: encrypted directly with the master key.
	plain, err := s.master.Open(nil, blob[:12], blob[12:], []byte(storeAAD))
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
	if s.dek == nil {
		// First write (new or legacy file): mint a per-file data key and wrap it
		// with the master key.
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
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Rotate re-encrypts the store under a fresh per-file data key. It is a single
// atomic write: the file is either fully readable with the old key or fully
// readable with the new one.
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

// KeyID is a short, non-secret fingerprint of the active data key. It exists so
// an operator (or a test) can see that two stores do not share a key.
func (s *EncryptedStore) KeyID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dek == nil {
		return "legacy-master-key"
	}
	sum := sha256.Sum256(s.dek)
	return hex.EncodeToString(sum[:6])
}

// StoreSummary is a read-only inventory of one encrypted store. The upkeep and
// preservation tooling reports these counts before and after an upgrade to prove
// that saved records survived.
type StoreSummary struct {
	Version       int    `json:"version"`
	Encryption    string `json:"encryption"`
	Opportunities int    `json:"opportunities"`
	Contacts      int    `json:"contacts"`
	Drafts        int    `json:"drafts"`
	PendingDrafts int    `json:"pending_drafts"`
	Accounts      int    `json:"accounts"`
	Suppressions  int    `json:"suppressions"`
	AuditEntries  int    `json:"audit_entries"`
	Negotiations  int    `json:"negotiations"`
	Signals       int    `json:"signals"`
	Deals         int    `json:"deals"`
	Proposals     int    `json:"proposals"`
	Campaigns     int    `json:"campaigns"`
	Thesis        bool   `json:"thesis"`
	Raise         bool   `json:"raise_profile"`
}

// SummarizeStore opens one store read-only and counts its records.
func SummarizeStore(path string, key []byte) (StoreSummary, error) {
	store, err := NewEncryptedStore(path, key)
	if err != nil {
		return StoreSummary{}, err
	}
	snapshot, err := store.Snapshot()
	if err != nil {
		return StoreSummary{}, err
	}
	summary := StoreSummary{
		Version:       snapshot.Version,
		Encryption:    "legacy-master-key",
		Opportunities: len(snapshot.Opportunities),
		Drafts:        len(snapshot.Drafts),
		Accounts:      len(snapshot.Accounts),
		Suppressions:  len(snapshot.Suppressions),
		AuditEntries:  len(snapshot.Audit),
		Negotiations:  len(snapshot.Negotiations),
		Signals:       len(snapshot.Signals),
		Deals:         len(snapshot.Deals),
		Proposals:     len(snapshot.Proposals),
		Campaigns:     len(snapshot.Campaigns),
		Thesis:        snapshot.Thesis != nil,
		Raise:         snapshot.Raise != nil,
	}
	if store.KeyID() != "legacy-master-key" {
		summary.Encryption = "wrapped-data-key"
	}
	for _, opportunity := range snapshot.Opportunities {
		summary.Contacts += len(opportunity.Contacts)
	}
	for _, draft := range snapshot.Drafts {
		if draft.Status == DraftPending {
			summary.PendingDrafts++
		}
	}
	return summary, nil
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
