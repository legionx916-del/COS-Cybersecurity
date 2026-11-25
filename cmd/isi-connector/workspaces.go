package main

import (
	"net/http"
	"sort"

	"COS-Cybersecurity/runtime/identity"
	"COS-Cybersecurity/runtime/partnership"
)

// workspaceSummary is the tenant list row: the workspace plus counts read from
// its own store, so an operator can see at a glance that data is separate.
type workspaceSummary struct {
	partnership.Workspace
	Opportunities int      `json:"opportunities"`
	Drafts        int      `json:"drafts"`
	Pending       int      `json:"pending_approval"`
	AuditEntries  int      `json:"audit_entries"`
	Configured    []string `json:"configured_mailboxes,omitempty"`
	Error         string   `json:"error,omitempty"`
}

func (s *server) workspacesReady(w http.ResponseWriter) bool {
	if s.workspaces != nil {
		return true
	}
	reason := "the workspace registry is unavailable"
	if s.workspacesErr != nil {
		reason = reason + ": " + partnership.RedactText(s.workspacesErr.Error())
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": reason})
	return false
}

func (s *server) summarize(workspace partnership.Workspace) workspaceSummary {
	summary := workspaceSummary{Workspace: workspace}
	service, err := s.workspaces.Service(workspace.ID)
	if err != nil {
		summary.Error = partnership.RedactText(err.Error())
		return summary
	}
	if opportunities, err := service.Opportunities(); err == nil {
		summary.Opportunities = len(opportunities)
	}
	if drafts, err := service.Drafts(); err == nil {
		summary.Drafts = len(drafts)
		for _, draft := range drafts {
			if draft.Status == partnership.DraftPending {
				summary.Pending++
			}
		}
	}
	if audit, err := service.Audit(); err == nil {
		summary.AuditEntries = len(audit)
	}
	if providers, err := service.Providers(); err == nil {
		for _, provider := range providers {
			if provider.Configured {
				summary.Configured = append(summary.Configured, provider.Name)
			}
		}
		sort.Strings(summary.Configured)
	}
	return summary
}

func (s *server) handleWorkspaceList(w http.ResponseWriter, r *http.Request) {
	if !s.workspacesReady(w) {
		return
	}
	list, err := s.workspaces.List()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	principal, authenticated := s.principal(r)
	summaries := make([]workspaceSummary, 0, len(list))
	for _, workspace := range list {
		// A signed-in user sees only the tenants they belong to. The shared
		// connector token remains the break-glass administrative path.
		if authenticated && !principal.Legacy && !principal.Can(workspace.ID, identity.PermRead) {
			continue
		}
		summaries = append(summaries, s.summarize(workspace))
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspaces": summaries})
}

func (s *server) handleWorkspaceCreate(w http.ResponseWriter, r *http.Request) {
	if !s.workspacesReady(w) {
		return
	}
	var body struct {
		Name  string `json:"name"`
		Actor string `json:"actor"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	workspace, err := s.workspaces.Create(body.Name, body.Actor)
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	// A user-created workspace must be reachable by its creator; the shared
	// connector token needs no membership.
	if principal, ok := s.principal(r); ok && principal.User != nil && s.identity != nil {
		if err := s.identity.GrantMembership(principal, workspace.ID, principal.User.ID, identity.RoleOwner); err != nil {
			writeIdentityError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"workspace": s.summarize(workspace)})
}

func (s *server) handleWorkspaceGet(w http.ResponseWriter, r *http.Request) {
	if !s.workspacesReady(w) {
		return
	}
	list, err := s.workspaces.List()
	if err != nil {
		writeOutreachError(w, err)
		return
	}
	for _, workspace := range list {
		if workspace.ID == r.PathValue("ws") {
			writeJSON(w, http.StatusOK, map[string]any{"workspace": s.summarize(workspace)})
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]any{"error": "workspace not found"})
}

// workspaceService resolves the tenant for a scoped request.
func (s *server) workspaceService(w http.ResponseWriter, id string) (*partnership.Service, bool) {
	if !s.workspacesReady(w) {
		return nil, false
	}
	service, err := s.workspaces.Service(id)
	if err != nil {
		writeOutreachError(w, err)
		return nil, false
	}
	return service, true
}

// registerWorkspaces mounts the tenant API and re-mounts the partnership module
// per workspace. Nothing about the module changes: each workspace simply gets
// its own Service, encrypted store and audit trail.
func (s *server) registerWorkspaces(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/workspaces", s.handleWorkspaceList)
	mux.HandleFunc("POST /v1/workspaces", s.handleWorkspaceCreate)
	mux.HandleFunc("GET /v1/workspaces/{ws}", s.handleWorkspaceGet)

	scoped := func(method, suffix string, handler func(*server, http.ResponseWriter, *http.Request)) {
		mux.HandleFunc(method+" /v1/workspaces/{ws}/partnership"+suffix, func(w http.ResponseWriter, r *http.Request) {
			service, ok := s.workspaceService(w, r.PathValue("ws"))
			if !ok {
				return
			}
			handler(&server{engine: s.engine, outreach: service, token: s.token}, w, r)
		})
	}

	routes := []struct {
		method  string
		suffix  string
		handler func(*server, http.ResponseWriter, *http.Request)
	}{
		{"GET", "/opportunities", (*server).handleOutreachOpportunities},
		{"POST", "/opportunities", (*server).handleOutreachAcceptResearch},
		{"POST", "/opportunities/{id}/stage", (*server).handleOutreachStage},
		{"POST", "/research", (*server).handleOutreachResearch},
		{"GET", "/drafts", (*server).handleOutreachDrafts},
		{"POST", "/drafts", (*server).handleOutreachCreateDraft},
		{"PATCH", "/drafts/{id}", (*server).handleOutreachUpdateDraft},
		{"POST", "/drafts/{id}/approve", (*server).handleOutreachApproveDraft},
		{"POST", "/drafts/{id}/send", (*server).handleOutreachSendDraft},
		{"POST", "/drafts/{id}/response", (*server).handleOutreachResponse},
		{"GET", "/providers", (*server).handleOutreachProviders},
		{"POST", "/providers/{name}/verify", (*server).handleOutreachVerifyProvider},
		{"PUT", "/accounts/{name}", (*server).handleOutreachSetAccount},
		{"DELETE", "/accounts/{name}", (*server).handleOutreachDeleteAccount},
		{"GET", "/suppressions", (*server).handleOutreachSuppressions},
		{"POST", "/suppressions", (*server).handleOutreachAddSuppression},
		{"GET", "/analytics", (*server).handleOutreachAnalytics},
		{"GET", "/audit", (*server).handleOutreachAudit},

		{"GET", "/thesis", (*server).handleBDGetThesis},
		{"PUT", "/thesis", (*server).handleBDSetThesis},
		{"POST", "/match", (*server).handleBDMatch},
		{"GET", "/deals", (*server).handleBDDeals},
		{"PUT", "/deals/{id}", (*server).handleBDSetDeal},
		{"DELETE", "/deals/{id}", (*server).handleBDDeleteDeal},
		{"GET", "/forecast", (*server).handleBDForecast},
		{"GET", "/follow-ups", (*server).handleBDFollowUps},
		{"GET", "/proposals", (*server).handleBDProposals},
		{"POST", "/opportunities/{id}/proposal", (*server).handleBDGenerateProposal},
		{"GET", "/raise", (*server).handleBDGetRaise},
		{"PUT", "/raise", (*server).handleBDSetRaise},
		{"GET", "/campaigns", (*server).handleBDCampaigns},
		{"POST", "/campaigns", (*server).handleBDCreateCampaign},
		{"POST", "/campaigns/{id}/plan", (*server).handleBDPlanCampaign},

		{"GET", "/negotiations", (*server).handleGrowthNegotiations},
		{"PUT", "/negotiations/{opportunity_id}", (*server).handleGrowthRecordNegotiation},
		{"GET", "/market-signals", (*server).handleGrowthSignals},
		{"POST", "/market-signals", (*server).handleGrowthAddSignal},
		{"POST", "/next-actions", (*server).handleGrowthNextActions},
		{"POST", "/next-actions/prepare", (*server).handleGrowthPrepareAction},
	}
	for _, route := range routes {
		scoped(route.method, route.suffix, route.handler)
	}
}
