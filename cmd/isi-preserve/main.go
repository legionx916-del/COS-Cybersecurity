// Command isi-preserve is the permanent ISI Preservation & Upgrade Manager.
//
// It exists so every future upgrade can answer three questions with evidence:
// what is in the installation now, what did the upgrade change, and did the saved
// data survive it. It is deliberately read-only with respect to the stores.
//
//	isi-preserve inspect                       # architecture and data inventory
//	isi-preserve snapshot -out DIR [-key FILE] # copy data + hash + record counts
//	isi-preserve verify -snapshot DIR [-key FILE]
//
// The shell wrapper scripts/isi-preserve.sh runs the regression and security
// tests around these commands and writes the human-readable report.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"COS-Cybersecurity/runtime/identity"
	"COS-Cybersecurity/runtime/partnership"
)

type fileRecord struct {
	Path     string                    `json:"path"`
	SHA256   string                    `json:"sha256"`
	Size     int64                     `json:"size"`
	Store    *partnership.StoreSummary `json:"store,omitempty"`
	Identity *identity.Stats           `json:"identity,omitempty"`
	Note     string                    `json:"note,omitempty"`
}

type manifest struct {
	Version   int            `json:"version"`
	CreatedAt time.Time      `json:"created_at"`
	Label     string         `json:"label,omitempty"`
	GitHead   string         `json:"git_head,omitempty"`
	GitTags   []string       `json:"git_tags,omitempty"`
	Files     []fileRecord   `json:"files"`
	Totals    map[string]int `json:"totals"`
	Notes     []string       `json:"notes,omitempty"`
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: isi-preserve <inspect|snapshot|verify> [flags]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "inspect":
		err = runInspect(os.Args[2:])
	case "snapshot":
		err = runSnapshot(os.Args[2:])
	case "verify":
		err = runVerify(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func loadKey(path string) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read key file: %w", err)
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("key file must be 64 hex characters: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("key file must decode to 32 bytes, got %d", len(key))
	}
	return key, nil
}

func hashFile(path string) (string, int64, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", 0, err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), int64(len(raw)), nil
}

// summarizeStore decrypts one store read-only when a key is available. source is
// the real file path; record.Path may be relative to the data directory.
func summarizeStore(record *fileRecord, source string, key []byte) {
	if key == nil {
		record.Note = "no key supplied; hash recorded without record counts"
		return
	}
	switch filepath.Base(source) {
	case "partnership.enc.json":
		summary, err := partnership.SummarizeStore(source, key)
		if err != nil {
			record.Note = "could not decrypt with the supplied key: " + err.Error()
			return
		}
		record.Store = &summary
	case "identity.enc.json":
		service, err := identity.NewService(source, key, identity.Options{PBKDF2Iterations: 1000})
		if err != nil {
			record.Note = "could not decrypt with the supplied key: " + err.Error()
			return
		}
		stats, err := service.Stats()
		if err != nil {
			record.Note = "could not count identity records: " + err.Error()
			return
		}
		record.Identity = &stats
	}
}

func collectTotals(files []fileRecord) map[string]int {
	totals := map[string]int{"files": len(files)}
	for _, file := range files {
		if file.Store != nil {
			totals["stores"]++
			totals["opportunities"] += file.Store.Opportunities
			totals["contacts"] += file.Store.Contacts
			totals["drafts"] += file.Store.Drafts
			totals["pending_drafts"] += file.Store.PendingDrafts
			totals["accounts"] += file.Store.Accounts
			totals["suppressions"] += file.Store.Suppressions
			totals["audit_entries"] += file.Store.AuditEntries
			totals["negotiations"] += file.Store.Negotiations
			totals["signals"] += file.Store.Signals
			totals["deals"] += file.Store.Deals
		}
		if file.Identity != nil {
			totals["identity_stores"]++
			totals["users"] += file.Identity.Users
			totals["memberships"] += file.Identity.Memberships
			totals["sessions"] += file.Identity.Sessions
		}
	}
	return totals
}

func gitValue(args ...string) string {
	command := exec.Command("git", args...)
	raw, err := command.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func runSnapshot(args []string) error {
	flags := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	dataDir := flags.String("data", "data", "data directory to snapshot")
	outDir := flags.String("out", "", "destination directory (required)")
	keyPath := flags.String("key", "", "master key file (64 hex characters) for record counts")
	label := flags.String("label", "", "free-text label for this snapshot")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*outDir) == "" {
		stamp := time.Now().UTC().Format("20060102T150405Z")
		*outDir = filepath.Join("artifacts", "preservation", stamp)
	}
	key, err := loadKey(*keyPath)
	if err != nil {
		return err
	}
	files, err := snapshotData(*dataDir, *outDir, key)
	if err != nil {
		return err
	}
	document := manifest{
		Version:   1,
		CreatedAt: time.Now().UTC(),
		Label:     *label,
		GitHead:   gitValue("rev-parse", "--short", "HEAD"),
		GitTags:   strings.Fields(gitValue("tag", "--points-at", "HEAD")),
		Files:     files,
		Totals:    collectTotals(files),
	}
	if key == nil {
		document.Notes = append(document.Notes, "No key was supplied, so only hashes were verified. Pass -key with the master key file to count saved records.")
	}
	if err := writeManifest(*outDir, document); err != nil {
		return err
	}
	if err := writeReport(*outDir, document); err != nil {
		return err
	}
	fmt.Printf("snapshot written to %s (%d files, %d stores, %d opportunities, %d users)\n",
		*outDir, len(files), document.Totals["stores"], document.Totals["opportunities"], document.Totals["users"])
	return nil
}

func snapshotData(dataDir, outDir string, key []byte) ([]fileRecord, error) {
	files := []fileRecord{}
	err := filepath.Walk(dataDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(dataDir, path)
		if err != nil {
			return err
		}
		hash, size, err := hashFile(path)
		if err != nil {
			return err
		}
		record := fileRecord{Path: relative, SHA256: hash, Size: size}
		summarizeStore(&record, path, key)
		files = append(files, record)

		target := filepath.Join(outDir, "data", relative)
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, raw, 0o600); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	if len(files) == 0 {
		files = append(files, fileRecord{Path: "(none)", Note: "no data files found"})
	}
	return files, nil
}

func writeManifest(outDir string, document manifest) error {
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, "manifest.json"), raw, 0o600)
}

func writeReport(outDir string, document manifest) error {
	var builder strings.Builder
	builder.WriteString("# Preservation snapshot\n\n")
	builder.WriteString("Created: " + document.CreatedAt.Format(time.RFC3339) + "\n\n")
	if document.Label != "" {
		builder.WriteString("Label: " + document.Label + "\n\n")
	}
	builder.WriteString("Git: `" + document.GitHead + "` " + strings.Join(document.GitTags, " ") + "\n\n")
	builder.WriteString("## Records\n\n")
	builder.WriteString("| Count | Value |\n| --- | --- |\n")
	keys := make([]string, 0, len(document.Totals))
	for name := range document.Totals {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	for _, name := range keys {
		builder.WriteString(fmt.Sprintf("| %s | %d |\n", name, document.Totals[name]))
	}
	builder.WriteString("\n## Files\n\n| File | Bytes | SHA-256 | Notes |\n| --- | --- | --- | --- |\n")
	for _, file := range document.Files {
		note := file.Note
		if file.Store != nil {
			note = fmt.Sprintf("%d opportunities, %d drafts, %d audit entries, %s", file.Store.Opportunities, file.Store.Drafts, file.Store.AuditEntries, file.Store.Encryption)
		}
		if file.Identity != nil {
			note = fmt.Sprintf("%d users, %d memberships, %d sessions", file.Identity.Users, file.Identity.Memberships, file.Identity.Sessions)
		}
		builder.WriteString(fmt.Sprintf("| `%s` | %d | `%s` | %s |\n", file.Path, file.Size, file.SHA256[:16]+"…", note))
	}
	if len(document.Notes) > 0 {
		builder.WriteString("\n## Notes\n\n")
		for _, note := range document.Notes {
			builder.WriteString("- " + note + "\n")
		}
	}
	builder.WriteString("\nEncrypted copies are written next to this report so a restore can be tested without touching the live stores.\n")
	return os.WriteFile(filepath.Join(outDir, "report.md"), []byte(builder.String()), 0o600)
}

func runVerify(args []string) error {
	flags := flag.NewFlagSet("verify", flag.ContinueOnError)
	snapshotDir := flags.String("snapshot", "", "snapshot directory created by snapshot (required)")
	dataDir := flags.String("data", "data", "live data directory")
	keyPath := flags.String("key", "", "master key file for record counts")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *snapshotDir == "" {
		return fmt.Errorf("-snapshot is required")
	}
	raw, err := os.ReadFile(filepath.Join(*snapshotDir, "manifest.json"))
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}
	var document manifest
	if err := json.Unmarshal(raw, &document); err != nil {
		return fmt.Errorf("parse manifest: %w", err)
	}
	key, err := loadKey(*keyPath)
	if err != nil {
		return err
	}

	failures := []string{}
	checked := 0
	for _, expected := range document.Files {
		if expected.Path == "(none)" {
			continue
		}
		live := filepath.Join(*dataDir, expected.Path)
		hash, size, err := hashFile(live)
		if err != nil {
			failures = append(failures, expected.Path+": missing or unreadable ("+err.Error()+")")
			continue
		}
		checked++
		if hash != expected.SHA256 || size != expected.Size {
			failures = append(failures, expected.Path+": content changed since the snapshot")
			continue
		}
		if key == nil {
			continue
		}
		current := fileRecord{Path: live}
		summarizeStore(&current, live, key)
		if expected.Store != nil {
			if current.Store == nil {
				failures = append(failures, expected.Path+": store could not be re-read")
				continue
			}
			if current.Store.Opportunities < expected.Store.Opportunities ||
				current.Store.Drafts < expected.Store.Drafts ||
				current.Store.AuditEntries < expected.Store.AuditEntries ||
				current.Store.Contacts < expected.Store.Contacts {
				failures = append(failures, fmt.Sprintf("%s: record counts went backwards (opportunities %d→%d, drafts %d→%d, audit %d→%d)",
					expected.Path, expected.Store.Opportunities, current.Store.Opportunities,
					expected.Store.Drafts, current.Store.Drafts,
					expected.Store.AuditEntries, current.Store.AuditEntries))
			}
		}
		if expected.Identity != nil {
			if current.Identity == nil {
				failures = append(failures, expected.Path+": identity store could not be re-read")
				continue
			}
			if current.Identity.Users < expected.Identity.Users || current.Identity.Memberships < expected.Identity.Memberships {
				failures = append(failures, fmt.Sprintf("%s: identity counts went backwards (users %d→%d, memberships %d→%d)",
					expected.Path, expected.Identity.Users, current.Identity.Users,
					expected.Identity.Memberships, current.Identity.Memberships))
			}
		}
	}

	// New files are allowed (an upgrade adds stores); removed ones are reported.
	liveFiles := map[string]bool{}
	_ = filepath.Walk(*dataDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		relative, relErr := filepath.Rel(*dataDir, path)
		if relErr == nil {
			liveFiles[relative] = true
		}
		return nil
	})
	added := []string{}
	for path := range liveFiles {
		found := false
		for _, expected := range document.Files {
			if expected.Path == path {
				found = true
				break
			}
		}
		if !found {
			added = append(added, path)
		}
	}
	sort.Strings(added)

	fmt.Printf("verified %d of %d files against the snapshot\n", checked, len(document.Files))
	if len(added) > 0 {
		fmt.Println("new since snapshot:", strings.Join(added, ", "))
	}
	if len(failures) > 0 {
		for _, failure := range failures {
			fmt.Println("FAIL", failure)
		}
		return fmt.Errorf("%d verification failure(s)", len(failures))
	}
	fmt.Println("PASS: every snapshotted file is byte-identical" + map[bool]string{true: " and no record count went backwards", false: ""}[key != nil])
	return nil
}

func runInspect(args []string) error {
	flags := flag.NewFlagSet("inspect", flag.ContinueOnError)
	root := flags.String("root", ".", "project root")
	dataDir := flags.String("data", "data", "data directory")
	keyPath := flags.String("key", "", "master key file for record counts")
	if err := flags.Parse(args); err != nil {
		return err
	}

	fmt.Println("ISI / Omnibot Buddy architecture inventory")
	fmt.Println("git:", firstNonEmpty(gitValue("rev-parse", "--short", "HEAD"), "unavailable"))
	fmt.Println("tags at HEAD:", firstNonEmpty(gitValue("tag", "--points-at", "HEAD"), "(none)"))
	fmt.Println("checkpoints:", firstNonEmpty(gitValue("tag", "--list", "*v1*"), "(none)"))

	modules := map[string]int{}
	_ = filepath.Walk(*root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			switch info.Name() {
			case "node_modules", ".next", ".git", "artifacts", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		dir := filepath.Dir(path)
		modules[dir]++
		return nil
	})
	dirs := make([]string, 0, len(modules))
	for dir := range modules {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	fmt.Printf("\nGo packages with source: %d\n", len(dirs))
	interesting := []string{"runtime/partnership", "runtime/identity", "runtime/aiconnect", "cmd/isi-connector", "cmd/isi-preserve"}
	for _, dir := range interesting {
		if count, ok := modules[dir]; ok {
			fmt.Printf("  %-26s %d file(s)\n", dir, count)
		}
	}

	fmt.Println("\nEmail providers:", strings.Join(partnership.RegisteredEmailProviders(), ", "))
	fmt.Println("Outreach categories:", len(partnership.Categories), "| approaches:", len(partnership.Approaches), "| tones:", len(partnership.Tones))
	fmt.Println("Roles:", joinRoles())

	key, err := loadKey(*keyPath)
	if err != nil {
		return err
	}
	files, err := filepath.Glob(filepath.Join(*dataDir, "*.enc.json"))
	if err != nil {
		return err
	}
	workspaceStores, _ := filepath.Glob(filepath.Join(*dataDir, "workspaces", "*", "partnership.enc.json"))
	files = append(files, workspaceStores...)
	fmt.Printf("\nEncrypted data files: %d\n", len(files))
	for _, path := range files {
		record := fileRecord{Path: path}
		summarizeStore(&record, path, key)
		note := record.Note
		if record.Store != nil {
			note = fmt.Sprintf("%d opportunities, %d drafts, %d accounts, %d audit entries (%s)",
				record.Store.Opportunities, record.Store.Drafts, record.Store.Accounts, record.Store.AuditEntries, record.Store.Encryption)
		}
		if record.Identity != nil {
			note = fmt.Sprintf("%d users, %d memberships, %d sessions", record.Identity.Users, record.Identity.Memberships, record.Identity.Sessions)
		}
		if note == "" {
			note = "ok"
		}
		fmt.Printf("  %-46s %s\n", strings.TrimPrefix(path, *dataDir+string(filepath.Separator)), note)
	}
	return nil
}

func joinRoles() string {
	names := make([]string, 0, len(identity.Roles))
	for _, role := range identity.Roles {
		names = append(names, string(role))
	}
	return strings.Join(names, ", ")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
