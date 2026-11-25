package aiconnect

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
	"sort"
	"strings"
	"time"
)

// Credential holds user-supplied secrets. Values are never serialised to an API
// response and never written to disk unencrypted.
type Credential struct {
	ProfileID string            `json:"profile_id"`
	Values    map[string]string `json:"values"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// SecretValues returns the values that must be redacted from any output.
func (c *Credential) SecretValues() []string {
	if c == nil {
		return nil
	}
	out := make([]string, 0, 6)
	for _, key := range []string{FieldAPIKey, FieldToken, FieldAccessToken, FieldRefreshToken, FieldClientSecret, FieldHeaderValue, FieldSecretKey, FieldSessionToken} {
		if v := strings.TrimSpace(c.Values[key]); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// Clone returns a deep copy so callers cannot mutate stored state.
func (c *Credential) Clone() *Credential {
	if c == nil {
		return nil
	}
	cp := &Credential{ProfileID: c.ProfileID, UpdatedAt: c.UpdatedAt, Values: make(map[string]string, len(c.Values))}
	for k, v := range c.Values {
		cp.Values[k] = v
	}
	return cp
}

// Fingerprint is a short, non-reversible identifier safe to display.
func (c *Credential) Fingerprint() string {
	secrets := c.SecretValues()
	if len(secrets) == 0 {
		return ""
	}
	sum := sha256.Sum256([]byte(secrets[0]))
	return hex.EncodeToString(sum[:4])
}

// ApplyDefaults fills empty secret fields from the base credential, so a
// refreshed access token does not erase the refresh token that produced it.
func (c *Credential) ApplyDefaults(base *Credential) {
	if c == nil || base == nil {
		return
	}
	if c.Values == nil {
		c.Values = map[string]string{}
	}
	for k, v := range base.Values {
		if strings.TrimSpace(c.Values[k]) == "" {
			c.Values[k] = v
		}
	}
}

// Redact replaces every occurrence of the given secrets in text.
func Redact(text string, secrets ...string) string {
	for _, s := range secrets {
		s = strings.TrimSpace(s)
		if len(s) < 4 {
			continue
		}
		text = strings.ReplaceAll(text, s, "«redacted»")
	}
	return text
}

// Store persists credentials encrypted at rest.
type Store interface {
	Save(Credential) error
	Load(profileID string) (Credential, bool, error)
	Delete(profileID string) error
}

// MemStore is an in-memory store used by tests and by degraded startup.
type MemStore struct {
	items map[string]Credential
}

// NewMemStore returns an empty in-memory credential store.
func NewMemStore() *MemStore { return &MemStore{items: map[string]Credential{}} }

func (m *MemStore) Save(c Credential) error {
	if m.items == nil {
		m.items = map[string]Credential{}
	}
	m.items[c.ProfileID] = *c.Clone()
	return nil
}

func (m *MemStore) Load(id string) (Credential, bool, error) {
	c, ok := m.items[id]
	if !ok {
		return Credential{}, false, nil
	}
	return *c.Clone(), true, nil
}

func (m *MemStore) Delete(id string) error {
	delete(m.items, id)
	return nil
}

type envelope struct {
	Version int    `json:"version"`
	Cipher  string `json:"cipher"`
	Data    string `json:"data"`
}

// FileStore is an AES-256-GCM encrypted JSON credential store.
type FileStore struct {
	path string
	aead cipher.AEAD
}

const storeAAD = "cos-isi-credential-store-v1"

// NewFileStore opens (or creates) an encrypted store at path.
func NewFileStore(path string, masterKey []byte) (*FileStore, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("master key must be 32 bytes, got %d", len(masterKey))
	}
	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create credential directory: %w", err)
		}
	}
	return &FileStore{path: path, aead: aead}, nil
}

func (f *FileStore) readAll() (map[string]Credential, error) {
	out := map[string]Credential{}
	raw, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("credential store is not valid JSON: %w", err)
	}
	if env.Cipher != "aes-256-gcm" {
		return nil, fmt.Errorf("unsupported credential store cipher %q", env.Cipher)
	}
	blob, err := base64.StdEncoding.DecodeString(env.Data)
	if err != nil {
		return nil, err
	}
	plain, err := f.aead.Open(nil, blob[:12], blob[12:], []byte(storeAAD))
	if err != nil {
		return nil, errors.New("credential store could not be decrypted (wrong master key or corrupt file)")
	}
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (f *FileStore) writeAll(items map[string]Credential) error {
	plain, err := json.Marshal(items)
	if err != nil {
		return err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := f.aead.Seal(nil, nonce, plain, []byte(storeAAD))
	blob := append(nonce, sealed...)
	env := envelope{Version: 1, Cipher: "aes-256-gcm", Data: base64.StdEncoding.EncodeToString(blob)}
	out, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return err
	}
	tmp := f.path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.path)
}

func (f *FileStore) Save(c Credential) error {
	items, err := f.readAll()
	if err != nil {
		return err
	}
	items[c.ProfileID] = *c.Clone()
	return f.writeAll(items)
}

func (f *FileStore) Load(id string) (Credential, bool, error) {
	items, err := f.readAll()
	if err != nil {
		return Credential{}, false, err
	}
	c, ok := items[id]
	if !ok {
		return Credential{}, false, nil
	}
	return *c.Clone(), true, nil
}

func (f *FileStore) Delete(id string) error {
	items, err := f.readAll()
	if err != nil {
		return err
	}
	if _, ok := items[id]; !ok {
		return nil
	}
	delete(items, id)
	return f.writeAll(items)
}

// IDs lists the profile IDs with stored credentials.
func (f *FileStore) IDs() ([]string, error) {
	items, err := f.readAll()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(items))
	for id := range items {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

// LoadOrCreateMasterKey reads a 32-byte key from env ("base64:"/"hex:" prefixed
// or raw hex) or from a 0600 key file, creating the file when absent.
func LoadOrCreateMasterKey(envValue, path string) ([]byte, error) {
	if envValue != "" {
		return decodeKey(envValue)
	}
	raw, err := os.ReadFile(path)
	if err == nil {
		return decodeKey(strings.TrimSpace(string(raw)))
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(key)), 0o600); err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

func decodeKey(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	switch {
	case strings.HasPrefix(value, "base64:"):
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, "base64:"))
		if err != nil {
			return nil, fmt.Errorf("master key is not valid base64: %w", err)
		}
		if len(raw) != 32 {
			return nil, fmt.Errorf("master key must decode to 32 bytes, got %d", len(raw))
		}
		return raw, nil
	case strings.HasPrefix(value, "hex:"):
		value = strings.TrimPrefix(value, "hex:")
	}
	raw, err := hex.DecodeString(value)
	if err != nil {
		return nil, errors.New("master key must be hex (" + fmt.Sprint(64) + " chars) or base64: prefixed")
	}
	if len(raw) != 32 {
		return nil, fmt.Errorf("master key must decode to 32 bytes, got %d", len(raw))
	}
	return raw, nil
}

// ValidateCredential rejects empty, oversized and whitespace-only input before
// anything is encrypted or sent to a provider.
func ValidateCredential(c Credential) error {
	if strings.TrimSpace(c.ProfileID) == "" {
		return fmt.Errorf("%w: credential has no profile", ErrInvalidRequest)
	}
	if len(c.Values) == 0 {
		return fmt.Errorf("%w: no credential fields supplied", ErrInvalidRequest)
	}
	for k, v := range c.Values {
		if len(k) > 64 {
			return fmt.Errorf("%w: credential field name too long", ErrInvalidRequest)
		}
		if len(v) > 8192 {
			return fmt.Errorf("%w: credential field %q exceeds 8192 bytes", ErrInvalidRequest, k)
		}
		if strings.ContainsAny(v, "\r\n") {
			return fmt.Errorf("%w: credential field %q must not contain newlines", ErrInvalidRequest, k)
		}
	}
	return nil
}
