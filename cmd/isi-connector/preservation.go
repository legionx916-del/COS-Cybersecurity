package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"COS-Cybersecurity/runtime/identity"
	"COS-Cybersecurity/runtime/partnership"
)

// handlePreservationStatus reports what the Preservation & Upgrade Manager would
// see: the code checkpoints, every encrypted store with its record counts, and
// each snapshot with a live verdict. It is read-only; it never writes, rotates or
// restores anything. The console uses it so preservation is visible, while the
// CLI remains the thing that actually takes snapshots.
func (s *server) handlePreservationStatus(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required", "code": "session_required"})
		return
	}
	// Preservation state is installation-wide, so it is owner-only for signed-in
	// users. The machine token (CLI) is allowed for automation.
	if !principal.Legacy && (principal.User == nil || !principal.User.IsOwner) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "only an installation owner may read preservation status"})
		return
	}

	dataRoot := envOr("ISI_DATA_DIR", "data")
	types := make([]map[string]any, 0, 6)
	addStore := func(label, path string) {
		if strings.TrimSpace(path) == "" {
			return
		}
		entry := map[string]any{"label": label, "path": relativeTo(dataRoot, path)}
		if _, err := os.Stat(path); err != nil {
			entry["state"] = "absent"
			types = append(types, entry)
			return
		}
		entry["state"] = "present"
		if strings.HasSuffix(path, "identity.enc.json") {
			service, err := identity.NewService(path, s.masterKey, identity.Options{PBKDF2Iterations: 1000})
			if err != nil {
				entry["error"] = "could not decrypt with the connector's master key"
			} else if stats, err := service.Stats(); err != nil {
				entry["error"] = err.Error()
			} else {
				entry["identity"] = stats
			}
		} else if strings.HasSuffix(path, "partnership.enc.json") {
			if summary, err := partnership.SummarizeStore(path, s.masterKey); err != nil {
				entry["error"] = "could not decrypt with the connector's master key"
			} else {
				entry["store"] = summary
			}
		} else if strings.HasSuffix(path, ".toolfabric.enc.json") && s.tools != nil {
			workspaceID := strings.TrimSuffix(filepath.Base(path), ".toolfabric.enc.json")
			if summary, err := s.tools.Summary(workspaceID); err != nil {
				entry["error"] = "could not read the tool fabric store"
			} else {
				entry["integrations"] = summary
			}
		} else if strings.HasSuffix(path, ".avatar.enc.json") && s.avatar != nil {
			workspaceID := strings.TrimSuffix(filepath.Base(path), ".avatar.enc.json")
			if versions, err := s.avatar.VersionCount(workspaceID); err != nil {
				entry["error"] = "could not read the avatar store"
			} else {
				entry["avatar"] = map[string]any{"versions": versions}
			}
		} else if strings.HasSuffix(path, ".assistant.enc.json") && s.assistant != nil {
			// Assistant conversations are inventoried too, so an upgrade can
			// prove it preserved them along with the business records.
			workspaceID := strings.TrimSuffix(filepath.Base(path), ".assistant.enc.json")
			if conversations, turns, err := s.assistant.ConversationCount(workspaceID); err != nil {
				entry["error"] = "could not read the assistant store"
			} else {
				entry["assistant"] = map[string]any{"conversations": conversations, "messages": turns}
			}
		}
		types = append(types, entry)
	}

	addStore("Credentials", s.credentialsPath)
	addStore("Partnership (default workspace)", s.partnershipPath)
	addStore("Identity", s.identityPath)
	addStore("Workspace index", s.workspaceIndexPath)
	if entries, err := os.ReadDir(s.workspaceDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				addStore("Workspace "+entry.Name(), filepath.Join(s.workspaceDir, entry.Name(), "partnership.enc.json"))
			}
		}
	}
	assistantDir := envOr("ISI_ASSISTANT_DIR", filepath.Join("data", "assistant"))
	if entries, err := os.ReadDir(assistantDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".assistant.enc.json") {
				continue
			}
			workspaceID := strings.TrimSuffix(entry.Name(), ".assistant.enc.json")
			addStore("Assistant conversations ("+workspaceID+")", filepath.Join(assistantDir, entry.Name()))
		}
	}

	avatarDir := envOr("ISI_AVATAR_DIR", filepath.Join("data", "avatar"))
	if entries, err := os.ReadDir(avatarDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".avatar.enc.json") {
				continue
			}
			workspaceID := strings.TrimSuffix(entry.Name(), ".avatar.enc.json")
			addStore("Avatar configuration ("+workspaceID+")", filepath.Join(avatarDir, entry.Name()))
		}
	}

	toolsDir := envOr("ISI_TOOLFABRIC_DIR", filepath.Join("data", "toolfabric"))
	if entries, err := os.ReadDir(toolsDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".toolfabric.enc.json") {
				continue
			}
			workspaceID := strings.TrimSuffix(entry.Name(), ".toolfabric.enc.json")
			addStore("Integrations ("+workspaceID+")", filepath.Join(toolsDir, entry.Name()))
		}
	}

	preservationDir := envOr("ISI_PRESERVATION_DIR", filepath.Join("artifacts", "preservation"))
	snapshots := []map[string]any{}
	if entries, err := os.ReadDir(preservationDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			dir := filepath.Join(preservationDir, entry.Name())
			raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
			if err != nil {
				continue
			}
			var document struct {
				CreatedAt time.Time      `json:"created_at"`
				Label     string         `json:"label"`
				GitHead   string         `json:"git_head"`
				GitTags   []string       `json:"git_tags"`
				Totals    map[string]int `json:"totals"`
				Files     []struct {
					Path   string `json:"path"`
					SHA256 string `json:"sha256"`
					Size   int64  `json:"size"`
				} `json:"files"`
			}
			if err := json.Unmarshal(raw, &document); err != nil {
				continue
			}
			verdict, changed := verifySnapshot(dataRoot, document.Files)
			snapshots = append(snapshots, map[string]any{
				"directory":  entry.Name(),
				"created_at": document.CreatedAt,
				"label":      document.Label,
				"git_head":   document.GitHead,
				"git_tags":   document.GitTags,
				"totals":     document.Totals,
				"verdict":    verdict,
				"changed":    changed,
			})
		}
	}
	sort.Slice(snapshots, func(i, j int) bool {
		return snapshots[i]["directory"].(string) > snapshots[j]["directory"].(string)
	})

	checkpoints := []map[string]string{}
	if output, err := exec.Command("git", "for-each-ref", "--sort=-creatordate", "--format=%(refname:short)|%(objectname:short)|%(creatordate:iso-strict)", "refs/tags").Output(); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
			parts := strings.Split(line, "|")
			if len(parts) != 3 {
				continue
			}
			checkpoints = append(checkpoints, map[string]string{"tag": parts[0], "commit": parts[1], "created_at": parts[2]})
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"head":             strings.TrimSpace(gitOutput("rev-parse", "--short", "HEAD")),
		"branch":           strings.TrimSpace(gitOutput("rev-parse", "--abbrev-ref", "HEAD")),
		"dirty":            strings.TrimSpace(gitOutput("status", "--porcelain")) != "",
		"checkpoints":      checkpoints,
		"stores":           types,
		"snapshots":        snapshots,
		"preservation_dir": preservationDir,
		"data_dir":         dataRoot,
		"checked_at":       time.Now().UTC(),
	})
}

func gitOutput(args ...string) string {
	output, err := exec.Command("git", args...).Output()
	if err != nil {
		return ""
	}
	return string(output)
}

func relativeTo(root, path string) string {
	relative, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(relative, "..") {
		return path
	}
	return relative
}

// verifySnapshot re-hashes the live files named by a snapshot manifest.
func verifySnapshot(dataRoot string, files []struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}) (string, []string) {
	changed := []string{}
	checked := 0
	for _, file := range files {
		if file.Path == "(none)" || file.Path == "" {
			continue
		}
		live := filepath.Join(dataRoot, file.Path)
		raw, err := os.ReadFile(live)
		if err != nil {
			changed = append(changed, file.Path+" (missing)")
			continue
		}
		checked++
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != file.SHA256 || int64(len(raw)) != file.Size {
			changed = append(changed, file.Path)
		}
	}
	if checked == 0 {
		return "NO_LIVE_DATA", changed
	}
	if len(changed) > 0 {
		return "CHANGED", changed
	}
	return "PASS", changed
}
