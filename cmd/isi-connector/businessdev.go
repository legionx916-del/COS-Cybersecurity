package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"COS-Cybersecurity/runtime/partnership"
)

// registerBusinessDevelopment mounts the partnership & business-development
// intelligence layer on the same token-guarded connector. It extends the
// outreach module: same store, same approval gate, same audit trail.
func (s *server) registerBusinessDevelopment(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/partnership/thesis", s.handleBDGetThesis)
	mux.HandleFunc("PUT /v1/partnership/thesis", s.handleBDSetThesis)
	mux.HandleFunc("POST /v1/partnership/match", s.handleBDMatch)
	mux.HandleFunc("GET /v1/partnership/deals", s.handleBDDeals)
	mux.HandleFunc("PUT /v1/partnership/deals/{id}", s.handleBDSetDeal)
	mux.HandleFunc("DELETE /v1/partnership/deals/{id}", s.handleBDDeleteDeal)
	mux.HandleFunc("GET /v1/partnership/forecast", s.handleBDForecast)
	mux.HandleFunc("GET /v1/partnership/follow-ups", s.handleBDFollowUps)
	mux.HandleFunc("GET /v1/partnership/proposals", s.handleBDProposals)
	mux.HandleFunc("POST /v1/partnership/opportunities/{id}/proposal", s.handleBDGenerateProposal)
	mux.HandleFunc("GET /v1/partnership/raise", s.handleBDGetRaise)
	mux.HandleFunc("PUT /v1/partnership/raise", s.handleBDSetRaise)
	mux.HandleFunc("GET /v1/partnership/campaigns", s.handleBDCampaigns)
	mux.HandleFunc("POST /v1/partnership/campaigns", s.handleBDCreateCampaign)
	mux.HandleFunc("POST /v1/partnership/campaigns/{id}/plan", s.handleBDPlanCampaign)
}

func (s *server) handleBDGetThesis(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	thesis, configured, err := s.outreach.Thesis()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"thesis":     thesis,
		"configured": configured,
		"defaults":   partnership.DefaultMatchWeights(),
	})
}

func (s *server) handleBDSetThesis(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var input partnership.ThesisInput
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	thesis, err := s.outreach.SetThesis(input)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"thesis": thesis})
}

func (s *server) handleBDMatch(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var input partnership.MatchInput
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	report, err := s.outreach.Match(input)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": report})
}

func (s *server) handleBDDeals(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	deals, err := s.outreach.Deals()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deals": deals})
}

func (s *server) handleBDSetDeal(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var input partnership.DealInput
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	input.OpportunityID = r.PathValue("id")
	deal, err := s.outreach.SetDeal(input)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deal": deal})
}

func (s *server) handleBDDeleteDeal(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	if err := s.outreach.DeleteDeal(r.PathValue("id"), "console operator"); err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *server) handleBDForecast(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	forecast, err := s.outreach.Forecast()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"forecast": forecast})
}

func (s *server) handleBDFollowUps(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	days := 14
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		if parsed, parseErr := strconv.Atoi(raw); parseErr == nil && parsed > 0 && parsed <= 365 {
			days = parsed
		}
	}
	report, err := s.outreach.FollowUps(time.Duration(days) * 24 * time.Hour)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"follow_ups": report})
}

func (s *server) handleBDProposals(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	proposals, err := s.outreach.Proposals()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposals": proposals})
}

func (s *server) handleBDGenerateProposal(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var input partnership.ProposalInput
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	input.OpportunityID = r.PathValue("id")
	proposal, err := s.outreach.GenerateProposal(input)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"proposal": proposal})
}

func (s *server) handleBDGetRaise(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	profile, configured, err := s.outreach.RaiseProfile()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"raise": profile, "configured": configured})
}

func (s *server) handleBDSetRaise(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var input partnership.RaiseProfileInput
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	profile, err := s.outreach.SetRaiseProfile(input)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"raise": profile})
}

func (s *server) handleBDCampaigns(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	campaigns, err := s.outreach.Campaigns()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"campaigns": campaigns})
}

func (s *server) handleBDCreateCampaign(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var input partnership.CampaignInput
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	campaign, err := s.outreach.CreateCampaign(input)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"campaign": campaign})
}

func (s *server) handleBDPlanCampaign(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var body struct {
		Limit int `json:"limit"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	plan, err := s.outreach.PlanCampaign(ctx, r.PathValue("id"), body.Limit, "console operator")
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": plan})
}
