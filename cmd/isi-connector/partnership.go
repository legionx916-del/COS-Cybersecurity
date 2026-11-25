package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"COS-Cybersecurity/runtime/partnership"
)

// registerPartnership mounts the Partnership & Outreach Intelligence module on
// the same token-guarded connector as the AI connection engine.
func (s *server) registerPartnership(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/partnership/opportunities", s.handleOutreachOpportunities)
	mux.HandleFunc("POST /v1/partnership/opportunities", s.handleOutreachAcceptResearch)
	mux.HandleFunc("POST /v1/partnership/opportunities/{id}/stage", s.handleOutreachStage)
	mux.HandleFunc("POST /v1/partnership/research", s.handleOutreachResearch)
	mux.HandleFunc("GET /v1/partnership/drafts", s.handleOutreachDrafts)
	mux.HandleFunc("POST /v1/partnership/drafts", s.handleOutreachCreateDraft)
	mux.HandleFunc("PATCH /v1/partnership/drafts/{id}", s.handleOutreachUpdateDraft)
	mux.HandleFunc("POST /v1/partnership/drafts/{id}/approve", s.handleOutreachApproveDraft)
	mux.HandleFunc("POST /v1/partnership/drafts/{id}/send", s.handleOutreachSendDraft)
	mux.HandleFunc("POST /v1/partnership/drafts/{id}/response", s.handleOutreachResponse)
	mux.HandleFunc("GET /v1/partnership/providers", s.handleOutreachProviders)
	mux.HandleFunc("POST /v1/partnership/providers/{name}/verify", s.handleOutreachVerifyProvider)
	mux.HandleFunc("PUT /v1/partnership/accounts/{name}", s.handleOutreachSetAccount)
	mux.HandleFunc("DELETE /v1/partnership/accounts/{name}", s.handleOutreachDeleteAccount)
	mux.HandleFunc("GET /v1/partnership/suppressions", s.handleOutreachSuppressions)
	mux.HandleFunc("POST /v1/partnership/suppressions", s.handleOutreachAddSuppression)
	mux.HandleFunc("GET /v1/partnership/analytics", s.handleOutreachAnalytics)
	mux.HandleFunc("GET /v1/partnership/audit", s.handleOutreachAudit)

	// Business development and relationship intelligence extend this module on
	// the same connector, store and approval gate.
	s.registerBusinessDevelopment(mux)
	s.registerGrowth(mux)

	// Multi-tenant workspaces mount the whole module again per tenant.
	s.registerWorkspaces(mux)
}

func (s *server) outreachReady(w http.ResponseWriter) bool {
	if s.outreach != nil {
		return true
	}
	reason := "the partnership store is unavailable"
	if s.outreachErr != nil {
		reason = reason + ": " + partnership.RedactText(s.outreachErr.Error())
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": reason})
	return false
}

func (s *server) handleOutreachOpportunities(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	opportunities, err := s.outreach.Opportunities()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"opportunities": opportunities})
}

func (s *server) handleOutreachResearch(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var input partnership.ResearchInput
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	result, err := s.outreach.Research(ctx, input)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"research": result})
}

func (s *server) handleOutreachAcceptResearch(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var body struct {
		Research partnership.ResearchResult `json:"research"`
		Actor    string                     `json:"actor"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	opportunity, created, err := s.outreach.AcceptResearch(body.Research, body.Actor)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"opportunity": opportunity, "created": created})
}

func (s *server) handleOutreachStage(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var body struct {
		Stage partnership.Stage `json:"stage"`
		Actor string            `json:"actor"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	opportunity, err := s.outreach.UpdateStage(r.PathValue("id"), body.Stage, body.Actor)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"opportunity": opportunity})
}

func (s *server) handleOutreachDrafts(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	drafts, err := s.outreach.Drafts()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"drafts": drafts})
}

func (s *server) handleOutreachCreateDraft(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var input partnership.DraftInput
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	draft, err := s.outreach.CreateDraft(ctx, input)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"draft": draft})
}

func (s *server) handleOutreachUpdateDraft(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var body struct {
		Subject string `json:"subject"`
		Body    string `json:"body"`
		Actor   string `json:"actor"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	draft, err := s.outreach.UpdateDraft(r.PathValue("id"), body.Subject, body.Body, body.Actor)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"draft": draft})
}

func (s *server) handleOutreachApproveDraft(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var body struct {
		ApprovedBy string `json:"approved_by"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	draft, err := s.outreach.ApproveDraft(r.PathValue("id"), body.ApprovedBy)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"draft": draft})
}

func (s *server) handleOutreachSendDraft(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var body struct {
		Provider string `json:"provider"`
		Actor    string `json:"actor"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	result, err := s.outreach.Send(ctx, partnership.SendInput{DraftID: r.PathValue("id"), Provider: body.Provider, Actor: body.Actor})
	if err != nil {
		writeJSON(w, outreachStatus(err), map[string]any{
			"error": partnership.RedactText(err.Error()),
			"draft": result.Draft,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

func (s *server) handleOutreachResponse(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var body struct {
		Outcome string `json:"outcome"`
		Note    string `json:"note"`
		Actor   string `json:"actor"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	draft, err := s.outreach.RecordResponse(r.PathValue("id"), body.Outcome, body.Note, body.Actor)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"draft": draft})
}

func (s *server) handleOutreachProviders(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	providers, err := s.outreach.Providers()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	limits := s.outreach.Limits()
	writeJSON(w, http.StatusOK, map[string]any{
		"providers":  providers,
		"registered": partnership.RegisteredEmailProviders(),
		"limits": map[string]any{
			"daily_send_limit":       limits.DailySendLimit,
			"duplicate_window_hours": int(limits.DuplicateWindow.Hours()),
			"max_draft_length":       limits.MaxDraftLength,
		},
	})
}

func (s *server) handleOutreachVerifyProvider(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	verification, err := s.outreach.VerifyProvider(ctx, r.PathValue("name"))
	if err != nil {
		writeJSON(w, outreachStatus(err), map[string]any{
			"error":        partnership.RedactText(err.Error()),
			"verification": verification,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"verification": verification})
}

func (s *server) handleOutreachSetAccount(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var account partnership.EmailAccount
	if err := decodeJSON(r, &account); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	status, err := s.outreach.SetAccount(r.PathValue("name"), account, "console operator")
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": status})
}

func (s *server) handleOutreachDeleteAccount(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	if err := s.outreach.DeleteAccount(r.PathValue("name"), "console operator"); err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *server) handleOutreachSuppressions(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	suppressions, err := s.outreach.Suppressions()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"suppressions": suppressions})
}

func (s *server) handleOutreachAddSuppression(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var body struct {
		Value  string `json:"value"`
		Kind   string `json:"kind"`
		Reason string `json:"reason"`
		Actor  string `json:"actor"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	suppression, err := s.outreach.AddSuppression(body.Value, body.Kind, body.Reason, body.Actor)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"suppression": suppression})
}

func (s *server) handleOutreachAnalytics(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	analytics, err := s.outreach.Analytics()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"analytics": analytics})
}

func (s *server) handleOutreachAudit(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	entries, err := s.outreach.Audit()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, parseErr := strconv.Atoi(raw); parseErr == nil && parsed > 0 && parsed <= 500 {
			limit = parsed
		}
	}
	if len(entries) > limit {
		entries = entries[:limit]
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit": entries})
}

func outreachStatus(err error) int {
	switch {
	case errors.Is(err, partnership.ErrInvalidRequest):
		return http.StatusBadRequest
	case errors.Is(err, partnership.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, partnership.ErrApprovalRequired), errors.Is(err, partnership.ErrDuplicateOutreach), errors.Is(err, partnership.ErrSuppressed):
		return http.StatusConflict
	case errors.Is(err, partnership.ErrInsufficientData):
		return http.StatusUnprocessableEntity
	case errors.Is(err, partnership.ErrLimitReached):
		return http.StatusTooManyRequests
	case errors.Is(err, partnership.ErrAuthFailed):
		return http.StatusUnauthorized
	case errors.Is(err, partnership.ErrProviderMissing):
		return http.StatusPreconditionRequired
	case errors.Is(err, partnership.ErrProviderFailed):
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}

func writeOutreachError(w http.ResponseWriter, err error) {
	writeJSON(w, outreachStatus(err), map[string]any{"error": partnership.RedactText(err.Error())})
}
