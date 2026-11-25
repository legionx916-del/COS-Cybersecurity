package main

import (
	"errors"
	"net/http"
	"strings"

	avatarruntime "COS-Cybersecurity/runtime/avatar"
)

// registerAvatar mounts the 3D companion surface. Configuration is stored per
// workspace in its own encrypted file and every change is a new revision.
func (s *server) registerAvatar(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/workspaces/{ws}/avatar", s.handleAvatarGet)
	mux.HandleFunc("GET /v1/workspaces/{ws}/avatar/versions", s.handleAvatarVersions)
	mux.HandleFunc("POST /v1/workspaces/{ws}/avatar/design", s.handleAvatarDesign)
	mux.HandleFunc("PUT /v1/workspaces/{ws}/avatar", s.handleAvatarSave)
	mux.HandleFunc("POST /v1/workspaces/{ws}/avatar/restore", s.handleAvatarRestore)
}

func (s *server) avatarService(w http.ResponseWriter, workspace string) (*avatarruntime.Service, bool) {
	if s.avatar == nil {
		reason := "the avatar store is unavailable"
		if s.avatarErr != nil {
			reason = reason + ": " + s.avatarErr.Error()
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": reason})
		return nil, false
	}
	if _, ok := s.workspaceService(w, workspace); !ok {
		return nil, false
	}
	service, err := s.avatar.Service(workspace)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "avatar store: " + err.Error()})
		return nil, false
	}
	return service, true
}

func (s *server) avatarActor(r *http.Request) string {
	principal, ok := s.principal(r)
	if !ok {
		return "unknown"
	}
	if principal.User != nil && principal.User.Email != "" {
		return principal.User.Email
	}
	return "workspace member"
}

// avatarEngine describes what the renderer actually supports. WebGPU is not
// enabled in this build and asset generation is not implemented; the UI reads
// these flags instead of pretending.
func avatarEngine() map[string]any {
	return map[string]any{
		"name":        "three.js",
		"webgl":       true,
		"webgpu":      false,
		"gltf_loader": true,
		"procedural":  true,
		"assets": map[string]any{
			"generation": false,
			"upload":     false,
			"stickers":   false,
			"gifs":       false,
			"voice":      false,
		},
		"detail": "real WebGL scene with procedural characters; model_url accepts an https GLB/glTF path",
	}
}

func (s *server) handleAvatarGet(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.avatarService(w, workspace)
	if !ok {
		return
	}
	state, err := service.Get(s.avatarActor(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.writeAvatarState(w, workspace, state, nil, nil, nil, true)
}

func (s *server) handleAvatarVersions(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.avatarService(w, workspace)
	if !ok {
		return
	}
	state, err := service.Get(s.avatarActor(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace": workspace,
		"current":   state.Current,
		"versions":  state.Versions,
	})
}

type avatarDesignRequest struct {
	Prompt string `json:"prompt"`
}

func (s *server) handleAvatarDesign(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.avatarService(w, workspace)
	if !ok {
		return
	}
	var payload avatarDesignRequest
	if err := decodeJSON(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	prompt := strings.TrimSpace(payload.Prompt)
	if prompt == "" || len(prompt) > 400 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "prompt must be 1–400 characters"})
		return
	}
	state, changes, decision, err := service.Design(prompt, s.avatarActor(r))
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, avatarruntime.ErrInvalidRequest) {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]any{"error": err.Error()})
		return
	}
	applied := len(changes) > 0
	s.writeAvatarState(w, workspace, state, changes, &decision, map[string]any{
		"prompt":  prompt,
		"applied": applied,
		"reason":  decision.Reason,
	}, false)
}

type avatarSaveRequest struct {
	Spec avatarruntime.Spec `json:"spec"`
}

func (s *server) handleAvatarSave(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.avatarService(w, workspace)
	if !ok {
		return
	}
	var payload avatarSaveRequest
	if err := decodeJSON(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	state, err := service.Save(payload.Spec, s.avatarActor(r), "manual save", nil)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, avatarruntime.ErrInvalidRequest) {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]any{"error": err.Error()})
		return
	}
	s.writeAvatarState(w, workspace, state, nil, nil, map[string]any{"applied": true, "reason": "saved as a new revision"}, false)
}

type avatarRestoreRequest struct {
	Revision int `json:"revision"`
}

func (s *server) handleAvatarRestore(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.avatarService(w, workspace)
	if !ok {
		return
	}
	var payload avatarRestoreRequest
	if err := decodeJSON(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	state, err := service.Restore(payload.Revision, s.avatarActor(r))
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, avatarruntime.ErrNotFound):
			status = http.StatusNotFound
		case errors.Is(err, avatarruntime.ErrInvalidRequest):
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]any{"error": err.Error()})
		return
	}
	s.writeAvatarState(w, workspace, state, nil, nil, map[string]any{"applied": true, "reason": "restored and saved as a new revision"}, false)
}

func (s *server) writeAvatarState(w http.ResponseWriter, workspace string, state avatarruntime.State, changes []avatarruntime.Change, decision *avatarruntime.Decision, result map[string]any, first bool) {
	body := map[string]any{
		"workspace":    workspace,
		"spec":         state.Spec,
		"versions":     state.Versions,
		"current":      state.Current,
		"edition":      state.Edition,
		"age_band":     state.AgeBand,
		"capabilities": state.Capabilities,
		"engine":       avatarEngine(),
		"policy": map[string]any{
			"disclaimer": "policy settings are declarative in this milestone; age is not verified and this is not a legal certification",
		},
	}
	if changes != nil {
		body["changes"] = changes
	}
	if decision != nil {
		body["decision"] = decision
	}
	if result != nil {
		body["result"] = result
	}
	if first {
		body["assets"] = map[string]any{
			"note": "image, sticker and GIF generation is not implemented in this milestone",
		}
	}
	writeJSON(w, http.StatusOK, body)
}
