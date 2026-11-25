package partnership

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeLegacyStore(t *testing.T, path string, key []byte, data *state) {
	t.Helper()
	plain, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal legacy state: %v", err)
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		t.Fatalf("nonce: %v", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("gcm: %v", err)
	}
	sealed := aead.Seal(nil, nonce, plain, []byte(storeAAD))
	env := map[string]any{
		"version": 1,
		"cipher":  "aes-256-gcm",
		"data":    base64.StdEncoding.EncodeToString(append(nonce, sealed...)),
	}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("write legacy store: %v", err)
	}
}

func legacyState(organization string) *state {
	data := emptyState()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	data.Opportunities = []Opportunity{{
		ID:           "opp_legacy",
		Organization: organization,
		Category:     CategoryStrategicPartnership,
		Stage:        StageIdentified,
		CreatedAt:    now,
		UpdatedAt:    now,
	}}
	return data
}

func TestStoresGetIndependentDataKeys(t *testing.T) {
	dir := t.TempDir()
	master := bytes.Repeat([]byte{3}, 32)
	first, err := NewEncryptedStore(filepath.Join(dir, "one", "partnership.enc.json"), master)
	if err != nil {
		t.Fatalf("first store: %v", err)
	}
	second, err := NewEncryptedStore(filepath.Join(dir, "two", "partnership.enc.json"), master)
	if err != nil {
		t.Fatalf("second store: %v", err)
	}
	if err := first.Update(func(st *state) error {
		st.Opportunities = legacyState("One Corp").Opportunities
		return nil
	}); err != nil {
		t.Fatalf("write first: %v", err)
	}
	if err := second.Update(func(st *state) error {
		st.Opportunities = legacyState("Two Corp").Opportunities
		return nil
	}); err != nil {
		t.Fatalf("write second: %v", err)
	}
	firstID, secondID := first.KeyID(), second.KeyID()
	if firstID == "" || firstID == secondID {
		t.Fatalf("data keys are not independent: %q vs %q", firstID, secondID)
	}
	// Each store's data key must be wrapped, not stored in clear.
	raw, err := os.ReadFile(filepath.Join(dir, "one", "partnership.enc.json"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Contains(raw, []byte("wrapped_key")) {
		t.Fatal("store file has no wrapped data key")
	}
	if bytes.Contains(raw, []byte("wrapped_key\":\"")) && bytes.Contains(raw, []byte(base64.StdEncoding.EncodeToString(master))) {
		t.Fatal("master key material appears in the store file")
	}
}

func TestLegacyStoreMigratesToAWrappedDataKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "partnership.enc.json")
	key := bytes.Repeat([]byte{4}, 32)
	writeLegacyStore(t, path, key, legacyState("Legacy Partner"))

	store, err := NewEncryptedStore(path, key)
	if err != nil {
		t.Fatalf("open legacy store: %v", err)
	}
	if store.KeyID() != "legacy-master-key" {
		t.Fatalf("legacy store reported a data key: %s", store.KeyID())
	}
	snapshot, err := store.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(snapshot.Opportunities) != 1 || snapshot.Opportunities[0].Organization != "Legacy Partner" {
		t.Fatalf("legacy records = %+v", snapshot.Opportunities)
	}

	// The first write migrates the file to a wrapped data key.
	if err := store.Update(func(st *state) error { return nil }); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if store.KeyID() == "legacy-master-key" {
		t.Fatal("store did not gain a data key on write")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read migrated: %v", err)
	}
	if !bytes.Contains(raw, []byte("wrapped_key")) {
		t.Fatal("migrated file has no wrapped key")
	}
	reopened, err := NewEncryptedStore(path, key)
	if err != nil {
		t.Fatalf("reopen migrated store: %v", err)
	}
	snapshot, err = reopened.Snapshot()
	if err != nil {
		t.Fatalf("snapshot after migration: %v", err)
	}
	if len(snapshot.Opportunities) != 1 || snapshot.Opportunities[0].Organization != "Legacy Partner" {
		t.Fatalf("records after migration = %+v", snapshot.Opportunities)
	}
	if reopened.KeyID() != store.KeyID() {
		t.Fatal("data key changed across reopen")
	}
}

func TestRotateReencryptsWithoutLosingRecords(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "partnership.enc.json")
	key := bytes.Repeat([]byte{6}, 32)
	store, err := NewEncryptedStore(path, key)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	if err := store.Update(func(st *state) error {
		st.Opportunities = legacyState("Rotating Corp").Opportunities
		st.Suppressions = []Suppression{{ID: "sup_1", Value: "blocked@example.com", Kind: "email", Reason: "test", CreatedBy: "tester", CreatedAt: time.Now().UTC()}}
		return nil
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	before := store.KeyID()
	beforeBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read before: %v", err)
	}
	if err := store.Rotate(); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	after := store.KeyID()
	if before == after {
		t.Fatal("rotation did not change the data key")
	}
	afterBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read after: %v", err)
	}
	if bytes.Equal(beforeBytes, afterBytes) {
		t.Fatal("storage bytes are unchanged after rotation")
	}
	reopened, err := NewEncryptedStore(path, key)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	snapshot, err := reopened.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(snapshot.Opportunities) != 1 || snapshot.Opportunities[0].Organization != "Rotating Corp" {
		t.Fatalf("records after rotation = %+v", snapshot.Opportunities)
	}
	if len(snapshot.Suppressions) != 1 || snapshot.Suppressions[0].Value != "blocked@example.com" {
		t.Fatalf("suppressions after rotation = %+v", snapshot.Suppressions)
	}
	if reopened.KeyID() != after {
		t.Fatal("rotated key does not match the reopened key")
	}

	if _, err := NewEncryptedStore(path, bytes.Repeat([]byte{9}, 32)); err == nil {
		t.Fatal("a different master key opened the rotated store")
	}
}

func TestWorkspaceKeyRotationIsPerTenant(t *testing.T) {
	registry, _, _ := newTestRegistry(t)
	tenant, err := registry.Create("Key Rotation Tenant", "owner")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	service, err := registry.Service(tenant.ID)
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	seedOrg(t, service, "Tenant Partner", "tenant@key.example")

	defaultKey, err := registry.KeyID("default")
	if err != nil {
		t.Fatalf("default key: %v", err)
	}
	tenantKey, err := registry.KeyID(tenant.ID)
	if err != nil {
		t.Fatalf("tenant key: %v", err)
	}
	if defaultKey == tenantKey {
		t.Fatal("workspaces share a data key")
	}
	if err := registry.Rotate(tenant.ID); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	rotatedKey, err := registry.KeyID(tenant.ID)
	if err != nil {
		t.Fatalf("rotated key: %v", err)
	}
	if rotatedKey == tenantKey {
		t.Fatal("tenant key did not change")
	}
	if unchanged, err := registry.KeyID("default"); err != nil || unchanged != defaultKey {
		t.Fatalf("default workspace key changed: %v %q", err, unchanged)
	}
	// The cached service was dropped, so the next lookup reads the rotated file.
	reopened, err := registry.Service(tenant.ID)
	if err != nil {
		t.Fatalf("service after rotate: %v", err)
	}
	opportunities, err := reopened.Opportunities()
	if err != nil || len(opportunities) != 1 {
		t.Fatalf("records after rotation = %+v err=%v", opportunities, err)
	}
	if err := registry.Rotate("wsp_missing"); err == nil {
		t.Fatal("rotating a missing workspace succeeded")
	}
}
