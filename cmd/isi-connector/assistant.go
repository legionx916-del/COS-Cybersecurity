package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"COS-Cybersecurity/runtime/aiconnect"
	"COS-Cybersecurity/runtime/assistant"
	"COS-Cybersecurity/runtime/identity"
	"COS-Cybersecurity/runtime/partnership"
)

// registerAssistant mounts the Omnibot Buddy conversational layer. It is the
// central experience of the application, but it is still one module on the same
// connector: it reads the workspace records the other modules saved and stores
// its conversations in a separate encrypted file per workspace.
func (s *server) registerAssistant(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/workspaces/{ws}/assistant/context", s.handleAssistantContext)
	mux.HandleFunc("GET /v1/workspaces/{ws}/assistant/conversations", s.handleAssistantConversations)
	mux.HandleFunc("GET /v1/workspaces/{ws}/assistant/conversations/{id}", s.handleAssistantConversation)
	mux.HandleFunc("DELETE /v1/workspaces/{ws}/assistant/conversations/{id}", s.handleAssistantDeleteConversation)
	mux.HandleFunc("POST /v1/workspaces/{ws}/assistant/messages", s.handleAssistantMessages)
}

func (s *server) assistantRegistry(w http.ResponseWriter) (*assistant.Registry, bool) {
	if s.assistant != nil {
		return s.assistant, true
	}
	reason := "the assistant store is unavailable"
	if s.assistantErr != nil {
		reason = reason + ": " + s.assistantErr.Error()
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": reason})
	return nil, false
}

func (s *server) handleAssistantContext(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	workspace := r.PathValue("ws")
	service, ok := s.workspaceService(w, workspace)
	if !ok {
		return
	}
	briefing := s.buildAssistantBriefing(principal, workspace, service)
	role := principal.Memberships[workspace]
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace":    workspace,
		"role":         string(role),
		"permissions":  briefing.Permissions,
		"briefing":     briefing,
		"capabilities": assistantCapabilities(role),
	})
}

func (s *server) handleAssistantConversations(w http.ResponseWriter, r *http.Request) {
	registry, ok := s.assistantRegistry(w)
	if !ok {
		return
	}
	workspace := r.PathValue("ws")
	if _, ok := s.workspaceService(w, workspace); !ok {
		return
	}
	store, err := registry.Store(workspace)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	conversations, err := assistant.NewService(store).Conversations()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversations": conversations})
}

func (s *server) handleAssistantConversation(w http.ResponseWriter, r *http.Request) {
	registry, ok := s.assistantRegistry(w)
	if !ok {
		return
	}
	workspace := r.PathValue("ws")
	if _, ok := s.workspaceService(w, workspace); !ok {
		return
	}
	store, err := registry.Store(workspace)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	conversation, err := assistant.NewService(store).Conversation(r.PathValue("id"))
	if err != nil {
		writeAssistantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversation": conversation})
}

func (s *server) handleAssistantDeleteConversation(w http.ResponseWriter, r *http.Request) {
	registry, ok := s.assistantRegistry(w)
	if !ok {
		return
	}
	workspace := r.PathValue("ws")
	if _, ok := s.workspaceService(w, workspace); !ok {
		return
	}
	store, err := registry.Store(workspace)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if err := assistant.NewService(store).Delete(r.PathValue("id")); err != nil {
		writeAssistantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *server) handleAssistantMessages(w http.ResponseWriter, r *http.Request) {
	registry, ok := s.assistantRegistry(w)
	if !ok {
		return
	}
	principal, ok := s.principal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	workspace := r.PathValue("ws")
	service, ok := s.workspaceService(w, workspace)
	if !ok {
		return
	}
	var body struct {
		Message        string `json:"message"`
		ConversationID string `json:"conversation_id"`
		Strategy       string `json:"strategy"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	store, err := registry.Store(workspace)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	briefing := s.buildAssistantBriefing(principal, workspace, service)

	// A model is only attached when at least one connection is ready. Otherwise
	// the service answers with the recorded briefing and labels it as such.
	var model assistant.Model
	if briefing.Models.Ready > 0 {
		model = engineAssistantModel{engine: s.engine}
	}
	asker := assistant.NewService(store, assistant.WithModel(model))

	ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
	defer cancel()
	result, err := asker.Ask(ctx, assistant.AskInput{
		WorkspaceID:    workspace,
		ConversationID: body.ConversationID,
		Message:        body.Message,
		Actor:          actorLabel(principal),
		Strategy:       body.Strategy,
		Briefing:       briefing,
	})
	if err != nil {
		writeAssistantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

func writeAssistantError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, assistant.ErrInvalidRequest):
		status = http.StatusBadRequest
	case errors.Is(err, assistant.ErrNotFound):
		status = http.StatusNotFound
	}
	writeJSON(w, status, map[string]any{"error": err.Error()})
}

// assistantCapabilities states, in the operator's words, what their role may do
// here. The assistant itself never writes records or sends anything.
func assistantCapabilities(role identity.Role) []string {
	out := []string{
		"ask the assistant and read recorded workspace context",
		"keep conversations in this workspace's encrypted store",
	}
	if role.Can(identity.PermWrite) {
		out = append(out, "delete assistant conversations")
		out = append(out, "edit business records on their own screens")
	} else {
		out = append(out, "cannot edit business records or delete conversations")
	}
	if role.Can(identity.PermSend) {
		out = append(out, "approve and send outreach from the outreach screen")
	} else {
		out = append(out, "cannot send or approve outreach")
	}
	if role.Can(identity.PermAdmin) {
		out = append(out, "manage members, credentials and workspace keys")
	}
	return out
}

// buildAssistantBriefing reads the workspace's saved records. It never estimates:
// every number here was entered by an operator or computed by the deterministic
// module that owns it.
func (s *server) buildAssistantBriefing(principal identity.Principal, workspace string, service *partnership.Service) assistant.Briefing {
	briefing := assistant.Briefing{
		WorkspaceID: workspace,
		RecordedAt:  time.Now().UTC(),
		Models:      s.modelStatus(),
	}
	role := principal.Memberships[workspace]
	briefing.Role = string(role)
	for _, permission := range role.Permissions() {
		briefing.Permissions = append(briefing.Permissions, string(permission))
	}
	if s.workspaces != nil {
		if list, err := s.workspaces.List(); err == nil {
			for _, item := range list {
				if item.ID == workspace {
					briefing.WorkspaceName = item.Name
					break
				}
			}
		}
	}
	if service == nil {
		briefing.Gaps = append(briefing.Gaps, "the business store is unavailable")
		return briefing
	}

	forecast, err := service.Forecast()
	if err != nil {
		briefing.Gaps = append(briefing.Gaps, "the forecast could not be read: "+partnership.RedactText(err.Error()))
	} else {
		briefing.Facts = append(briefing.Facts, assistant.Fact{
			Label: "Deals",
			Value: fmt.Sprintf("%d open, %d won, %d signed contract(s)", forecast.OpenDeals, forecast.WonDeals, forecast.ContractsSigned),
		})
		if len(forecast.Currencies) == 0 {
			briefing.Facts = append(briefing.Facts, assistant.Fact{Label: "Pipeline", Value: "no deal values are recorded"})
		}
		for index, currency := range forecast.Currencies {
			if index >= 2 {
				break
			}
			briefing.Facts = append(briefing.Facts, assistant.Fact{
				Label: "Weighted pipeline (" + currency.Currency + ")",
				Value: fmt.Sprintf("%s open value; %s contracted; %s realized",
					formatCents(currency.OpenValueCents, currency.Currency),
					formatCents(currency.ContractedCents, currency.Currency),
					formatCents(currency.RealizedCents, currency.Currency)),
			})
		}
		for index, warning := range forecast.Warnings {
			if index >= 2 {
				break
			}
			briefing.Gaps = append(briefing.Gaps, warning)
		}
	}

	actions, actionErr := service.NextActions(partnership.ActionInput{Limit: 5})
	if actionErr != nil {
		briefing.Gaps = append(briefing.Gaps, "ranked actions could not be computed: "+partnership.RedactText(actionErr.Error()))
	} else {
		for _, action := range actions.Actions {
			briefing.Items = append(briefing.Items, assistant.Item{
				Kind:    "next_action",
				Title:   action.Organization,
				Detail:  action.Action,
				Due:     action.Due,
				Overdue: action.Overdue,
			})
		}
		for index, warning := range actions.Warnings {
			if index >= 2 {
				break
			}
			briefing.Gaps = append(briefing.Gaps, warning)
		}
	}

	followUps, err := service.FollowUps(14 * 24 * time.Hour)
	if err != nil {
		briefing.Gaps = append(briefing.Gaps, "follow-ups could not be read: "+partnership.RedactText(err.Error()))
	} else {
		dueSoon := 0
		for _, item := range followUps.Due {
			if !item.Overdue {
				dueSoon++
			}
		}
		briefing.Facts = append(briefing.Facts, assistant.Fact{
			Label: "Follow-ups",
			Value: fmt.Sprintf("%d overdue, %d due within 14 days, %d awaiting a reply", followUps.Overdue, dueSoon, len(followUps.AwaitingReply)),
		})
		for index, item := range followUps.Due {
			if index >= 4 {
				break
			}
			briefing.Items = append(briefing.Items, assistant.Item{
				Kind:    "follow_up",
				Title:   item.Organization,
				Detail:  item.Action,
				Due:     item.Due,
				Overdue: item.Overdue,
			})
		}
	}

	drafts, err := service.Drafts()
	if err != nil {
		briefing.Gaps = append(briefing.Gaps, "drafts could not be read: "+partnership.RedactText(err.Error()))
	} else {
		pending, sent := 0, 0
		for _, draft := range drafts {
			switch draft.Status {
			case partnership.DraftPending, partnership.DraftApproved:
				pending++
			case partnership.DraftSent:
				sent++
			}
		}
		briefing.Facts = append(briefing.Facts, assistant.Fact{
			Label: "Outreach",
			Value: fmt.Sprintf("%d awaiting approval, %d sent", pending, sent),
		})
		for _, draft := range drafts {
			if draft.Status != partnership.DraftPending || len(briefing.Items) > 14 {
				continue
			}
			briefing.Items = append(briefing.Items, assistant.Item{
				Kind:   "draft",
				Title:  firstNonEmptyString(draft.RecipientName, draft.RecipientEmail, "draft "+draft.ID),
				Detail: firstNonEmptyString(draft.Subject, "awaiting approval"),
			})
		}
	}

	if opportunities, err := service.Opportunities(); err == nil {
		inMotion := 0
		for _, opportunity := range opportunities {
			if opportunity.Stage != partnership.StageIdentified {
				inMotion++
			}
		}
		briefing.Facts = append(briefing.Facts, assistant.Fact{
			Label: "Relationships",
			Value: fmt.Sprintf("%d organizations, %d in motion", len(opportunities), inMotion),
		})
	}

	if negotiations, err := service.Negotiations(); err == nil {
		open := 0
		for _, negotiation := range negotiations {
			switch negotiation.Status {
			case "SIGNED", "CLOSED", "DECLINED":
			default:
				open++
			}
		}
		briefing.Facts = append(briefing.Facts, assistant.Fact{
			Label: "Negotiations",
			Value: fmt.Sprintf("%d open of %d recorded", open, len(negotiations)),
		})
		for index, negotiation := range negotiations {
			if index >= 3 || open == 0 {
				break
			}
			briefing.Items = append(briefing.Items, assistant.Item{
				Kind:   "negotiation",
				Title:  negotiation.Organization,
				Detail: strings.ReplaceAll(string(negotiation.Status), "_", " "),
			})
		}
	}

	return briefing
}

// modelStatus reports which connections are actually ready, so neither the UI nor
// the prompt can claim a model answered when none is connected.
func (s *server) modelStatus() assistant.Models {
	status := assistant.Models{}
	if s.engine == nil {
		status.Detail = "the connection engine is unavailable"
		return status
	}
	report := s.engine.Health()
	status.Ready = report.Ready
	status.Total = report.Total
	for _, profile := range report.Profiles {
		if profile.State == aiconnect.StateVerified || profile.State == aiconnect.StateConnected {
			status.Connected = append(status.Connected, firstNonEmptyString(profile.Name, profile.ID))
		}
	}
	if status.Ready == 0 {
		status.Detail = "no verified model connection; connect one under AI connections"
	}
	return status
}

// engineAssistantModel is the only place the assistant touches the connection
// engine. Credentials stay inside the engine; this adapter sees text.
type engineAssistantModel struct {
	engine *aiconnect.Engine
}

func (m engineAssistantModel) Generate(ctx context.Context, req assistant.ModelRequest) (assistant.ModelReply, error) {
	if m.engine == nil {
		return assistant.ModelReply{}, assistant.ErrNoModel
	}
	request := aiconnect.Request{Prompt: req.Prompt, System: req.System, MaxTokens: req.MaxTokens}
	if req.Strategy == "panel" {
		result, err := m.engine.Orchestrate(ctx, aiconnect.OrchestrationRequest{
			Request:   request,
			Strategy:  aiconnect.StrategyFanout,
			MaxAgents: 3,
		})
		if err != nil {
			return assistant.ModelReply{}, modelFailure(err)
		}
		answer := ""
		panel := []string{}
		if result != nil {
			answer = strings.TrimSpace(result.Answer)
			for _, output := range result.Outputs {
				if output.Error == "" && strings.TrimSpace(output.Text) != "" {
					panel = append(panel, output.ProfileID)
				}
			}
		}
		if answer == "" {
			return assistant.ModelReply{}, fmt.Errorf("%w: the panel returned no answer", assistant.ErrModelFailed)
		}
		return assistant.ModelReply{Text: answer, ProfileID: firstNonEmptyString(result.ProfileID, ""), Panel: panel}, nil
	}
	result, err := m.engine.Route(ctx, request)
	if err != nil {
		return assistant.ModelReply{}, modelFailure(err)
	}
	if result == nil || result.Response == nil || strings.TrimSpace(result.Response.Text) == "" {
		return assistant.ModelReply{}, fmt.Errorf("%w: the model returned an empty answer", assistant.ErrModelFailed)
	}
	return assistant.ModelReply{
		Text:      result.Response.Text,
		ProfileID: result.ProfileID,
		Model:     result.Response.Model,
	}, nil
}

func modelFailure(err error) error {
	if errors.Is(err, aiconnect.ErrNotConnected) {
		return assistant.ErrNoModel
	}
	return fmt.Errorf("%w: %s", assistant.ErrModelFailed, aiconnect.Redact(err.Error()))
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func formatCents(cents int64, currency string) string {
	negative := cents < 0
	if negative {
		cents = -cents
	}
	whole := strconv.FormatInt(cents/100, 10)
	grouped := make([]byte, 0, len(whole)+len(whole)/3)
	for index, digit := range []byte(whole) {
		if index > 0 && (len(whole)-index)%3 == 0 {
			grouped = append(grouped, ',')
		}
		grouped = append(grouped, digit)
	}
	amount := string(grouped)
	if fraction := cents % 100; fraction != 0 {
		amount += fmt.Sprintf(".%02d", fraction)
	}
	if negative {
		amount = "-" + amount
	}
	if strings.TrimSpace(currency) == "" {
		currency = "USD"
	}
	return currency + " " + amount
}
