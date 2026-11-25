package main

import (
	"context"
	"net/http"
	"time"

	"COS-Cybersecurity/runtime/partnership"
)

// registerGrowth mounts negotiation, market-signal and next-best-action routes
// on the default workspace. The same handlers are mounted per workspace by
// registerWorkspaces.
func (s *server) registerGrowth(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/partnership/negotiations", s.handleGrowthNegotiations)
	mux.HandleFunc("PUT /v1/partnership/negotiations/{opportunity_id}", s.handleGrowthRecordNegotiation)
	mux.HandleFunc("GET /v1/partnership/market-signals", s.handleGrowthSignals)
	mux.HandleFunc("POST /v1/partnership/market-signals", s.handleGrowthAddSignal)
	mux.HandleFunc("POST /v1/partnership/next-actions", s.handleGrowthNextActions)
	mux.HandleFunc("POST /v1/partnership/next-actions/prepare", s.handleGrowthPrepareAction)
}

func (s *server) handleGrowthNegotiations(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	negotiations, err := s.outreach.Negotiations()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"negotiations": negotiations})
}

func (s *server) handleGrowthRecordNegotiation(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var input partnership.NegotiationInput
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	input.OpportunityID = r.PathValue("opportunity_id")
	negotiation, err := s.outreach.RecordNegotiation(input)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"negotiation": negotiation})
}

func (s *server) handleGrowthSignals(w http.ResponseWriter, _ *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	signals, err := s.outreach.MarketSignals()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"signals": signals, "kinds": partnership.SignalKinds})
}

func (s *server) handleGrowthAddSignal(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var input partnership.MarketSignalInput
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	signal, err := s.outreach.AddMarketSignal(input)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"signal": signal})
}

func (s *server) handleGrowthNextActions(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var input partnership.ActionInput
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	report, err := s.outreach.NextActions(input)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"next_actions": report})
}

func (s *server) handleGrowthPrepareAction(w http.ResponseWriter, r *http.Request) {
	if !s.outreachReady(w) {
		return
	}
	var input partnership.PrepareActionInput
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	draft, err := s.outreach.PrepareNextAction(ctx, input)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"draft": draft})
}
