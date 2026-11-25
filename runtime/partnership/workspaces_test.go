package partnership

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixedWorkspaceClock() time.Time { return time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC) }

func newTestRegistry(t *testing.T) (*WorkspaceRegistry, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	key := bytes.Repeat([]byte{9}, 32)
	registry, err := NewWorkspaceRegistry(
		filepath.Join(dir, "workspaces.enc.json"),
		filepath.Join(dir, "workspaces"),
		filepath.Join(dir, "default", "partnership.enc.json"),
		key,
		WorkspaceOptions{Now: fixedWorkspaceClock},
	)
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	return registry, dir, key
}

func TestWorkspacesIsolateRecordsCredentialsAndAudit(t *testing.T) {
	registry, _, _ := newTestRegistry(t)

	created, err := registry.Create("Acme Growth", "owner@acme.example")
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	if created.Slug != "acme-growth" || created.ID == "" || created.IsDefault {
		t.Fatalf("created workspace = %+v", created)
	}

	defaultService, err := registry.DefaultService()
	if err != nil {
		t.Fatalf("default service: %v", err)
	}
	tenantService, err := registry.Service(created.ID)
	if err != nil {
		t.Fatalf("tenant service: %v", err)
	}
	if defaultService == tenantService {
		t.Fatal("both workspaces share one service")
	}

	seedOrg(t, defaultService, "Default Partner", "dana@default.example")
	seedOrg(t, tenantService, "Tenant Partner", "sam@tenant.example")

	defaultOpportunities, err := defaultService.Opportunities()
	if err != nil {
		t.Fatalf("default opportunities: %v", err)
	}
	if len(defaultOpportunities) != 1 || defaultOpportunities[0].Organization != "Default Partner" {
		t.Fatalf("default workspace saw %+v", defaultOpportunities)
	}
	tenantOpportunities, err := tenantService.Opportunities()
	if err != nil {
		t.Fatalf("tenant opportunities: %v", err)
	}
	if len(tenantOpportunities) != 1 || tenantOpportunities[0].Organization != "Tenant Partner" {
		t.Fatalf("tenant workspace saw %+v", tenantOpportunities)
	}

	// A mailbox authorized in one workspace must not configure another.
	if _, err := defaultService.SetAccount("smtp", EmailAccount{
		Account:  "ops@default.example",
		Password: "not-a-real-password",
		Settings: map[string]string{"host": "127.0.0.1", "port": "2525"},
	}, "owner"); err != nil {
		t.Fatalf("authorize mailbox: %v", err)
	}
	tenantProviders, err := tenantService.Providers()
	if err != nil {
		t.Fatalf("tenant providers: %v", err)
	}
	for _, provider := range tenantProviders {
		if provider.Configured {
			t.Fatalf("tenant inherited %s credentials from the default workspace", provider.Name)
		}
	}

	// Audit trails are separate.
	tenantAudit, err := tenantService.Audit()
	if err != nil {
		t.Fatalf("tenant audit: %v", err)
	}
	for _, entry := range tenantAudit {
		if entry.Action == "account.authorized" {
			t.Fatal("the default workspace's mailbox authorization appears in the tenant audit trail")
		}
	}
	defaultAudit, err := defaultService.Audit()
	if err != nil {
		t.Fatalf("default audit: %v", err)
	}
	if len(defaultAudit) == 0 || len(tenantAudit) == 0 {
		t.Fatal("expected both workspaces to have their own audit records")
	}
}

func TestWorkspaceIndexIsEncryptedAndSurvivesReopen(t *testing.T) {
	registry, dir, key := newTestRegistry(t)
	workspace, err := registry.Create("Kestrel Fund", "owner")
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	service, err := registry.Service(workspace.ID)
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	seedOrg(t, service, "Kestrel Portfolio Co", "team@portfolio.example")

	indexPath := filepath.Join(dir, "workspaces.enc.json")
	raw, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("read index: %v", err)
	}
	if bytes.Contains(raw, []byte("Kestrel Fund")) {
		t.Fatal("workspace name is stored in clear text")
	}
	info, err := os.Stat(indexPath)
	if err != nil {
		t.Fatalf("stat index: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("index mode = %v, want 0600", info.Mode().Perm())
	}

	reopened, err := NewWorkspaceRegistry(indexPath, filepath.Join(dir, "workspaces"), filepath.Join(dir, "default", "partnership.enc.json"), key, WorkspaceOptions{Now: fixedWorkspaceClock})
	if err != nil {
		t.Fatalf("reopen registry: %v", err)
	}
	list, err := reopened.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 || !list[0].IsDefault || list[1].ID != workspace.ID {
		t.Fatalf("list after reopen = %+v", list)
	}
	sameService, err := reopened.Service(workspace.ID)
	if err != nil {
		t.Fatalf("service after reopen: %v", err)
	}
	opportunities, err := sameService.Opportunities()
	if err != nil {
		t.Fatalf("opportunities after reopen: %v", err)
	}
	if len(opportunities) != 1 || opportunities[0].Organization != "Kestrel Portfolio Co" {
		t.Fatalf("tenant records did not survive reopen: %+v", opportunities)
	}

	wrongKey := bytes.Repeat([]byte{1}, 32)
	if _, err := NewWorkspaceRegistry(indexPath, filepath.Join(dir, "workspaces"), filepath.Join(dir, "default", "partnership.enc.json"), wrongKey, WorkspaceOptions{}); err == nil {
		t.Fatal("a wrong master key opened the workspace index")
	}
}

func TestWorkspaceValidationAndLookup(t *testing.T) {
	registry, _, _ := newTestRegistry(t)
	if _, err := registry.Create("   ", "owner"); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("empty name: err = %v", err)
	}
	if _, err := registry.Create("default", "owner"); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("reserved name: err = %v", err)
	}
	if _, err := registry.Create("Acme Growth", "owner"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := registry.Create("acme growth!", "owner"); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("duplicate slug: err = %v", err)
	}
	if !strings.Contains(errString(registry, "missing"), "not found") {
		t.Fatalf("unknown workspace did not report not found: %s", errString(registry, "missing"))
	}
	if defaultService, err := registry.DefaultService(); err != nil || defaultService == nil {
		t.Fatalf("default service: %v", err)
	}
}

func errString(registry *WorkspaceRegistry, id string) string {
	_, err := registry.Service(id)
	if err == nil {
		return ""
	}
	return err.Error()
}
