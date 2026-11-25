package aiconnect

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// ConfigStore persists the non-secret part of a profile (endpoint, model, name,
// priority) so a restart does not silently forget where a connection pointed.
// It deliberately does not touch credentials: those live in the encrypted Store.
type ConfigStore interface {
	Load() (map[string]ProfileConfig, error)
	Save(map[string]ProfileConfig) error
}

// FileConfigStore is a 0600 JSON file of profile configuration.
type FileConfigStore struct {
	path string
}

// NewFileConfigStore prepares the directory for a configuration file.
func NewFileConfigStore(path string) (*FileConfigStore, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	return &FileConfigStore{path: path}, nil
}

func (f *FileConfigStore) Load() (map[string]ProfileConfig, error) {
	raw, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]ProfileConfig{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]ProfileConfig{}
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (f *FileConfigStore) Save(configs map[string]ProfileConfig) error {
	raw, err := json.MarshalIndent(configs, "", "  ")
	if err != nil {
		return err
	}
	tmp := f.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.path)
}

// MemConfigStore keeps configuration in memory for tests.
type MemConfigStore struct {
	items map[string]ProfileConfig
}

// NewMemConfigStore returns an empty in-memory configuration store.
func NewMemConfigStore() *MemConfigStore {
	return &MemConfigStore{items: map[string]ProfileConfig{}}
}

func (m *MemConfigStore) Load() (map[string]ProfileConfig, error) {
	out := make(map[string]ProfileConfig, len(m.items))
	for k, v := range m.items {
		out[k] = v
	}
	return out, nil
}

func (m *MemConfigStore) Save(configs map[string]ProfileConfig) error {
	if m.items == nil {
		m.items = map[string]ProfileConfig{}
	}
	for k, v := range configs {
		m.items[k] = v
	}
	return nil
}
