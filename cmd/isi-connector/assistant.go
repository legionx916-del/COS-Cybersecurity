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
	"COS-Cybersecurity/runtime/intelligence"
)

// registerAssistant mounts the Omnibot Buddy intelligence surface. The assistant
// plans, runs read-only tools over the workspace, asks the connection engine, and
// verifies the answer against the evidence it gathered.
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
	reader := assistantReader{server: s, principal: principal, workspace: workspace, service: service}
	catalog := []map[string]string{}
	for _, tool := range reader.registry().List() {
		catalog = append(catalog, map[string]string{"name": tool.Name, "description": tool.Description})
	}
	briefing := s.buildAssistantBriefing(principal, workspace, service)
	role := principal.Memberships[workspace]
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace":    workspace,
		"role":         string(role),
		"permissions":  briefing.Permissions,
		"briefing":     briefing,
		"capabilities": assistantCapabilities(role),
		"tools":        catalog,
		"strategies":   []string{intelligence.StrategyAuto, intelligence.StrategyPanel, intelligence.StrategyChain},
		"planner":      "deterministic intent rules; every reply carries the plan it used",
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
	reader := assistantReader{server: s, principal: principal, workspace: workspace, service: service}

	// A model is only attached when at least one connection is ready; otherwise
	// the planner still runs the tools and the reply is the labelled briefing.
	var model assistant.Model
	if briefing.Models.Ready > 0 {
		model = engineAssistantModel{engine: s.engine}
	}
	asker := assistant.NewService(
		store,
		assistant.WithModel(model),
		assistant.WithTools(reader.registry()),
	)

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
		"run read-only workspace tools (pipeline, actions, follow-ups, outreach, negotiations, models)",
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
	if req.Strategy == intelligence.StrategyPanel {
		return m.panel(ctx, request)
	}
	// "auto" and "chain" both use the engine's documented routing, which picks
	// the best ready candidate and applies its own failover rules.
	base := request
	result, err := m.engine.Route(ctx, base)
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

// panel asks several connected models, then merges their answers with one more
// routing call. The merged answer is labelled as synthesized and every consulted
// profile is recorded.
func (m engineAssistantModel) panel(ctx context.Context, request aiconnect.Request) (assistant.ModelReply, error) {
	result, err := m.engine.Orchestrate(ctx, aiconnect.OrchestrationRequest{
		Request:   request,
		Strategy:  aiconnect.StrategyFanout,
		MaxAgents: 3,
	})
	if err != nil && (result == nil || result.Answer == "") {
		return assistant.ModelReply{}, modelFailure(err)
	}
	candidates := []aiconnect.AgentOutput{}
	panel := []string{}
	if result != nil {
		for _, output := range result.Outputs {
			if output.Error != "" || strings.TrimSpace(output.Text) == "" {
				continue
			}
			candidates = append(candidates, output)
			panel = append(panel, output.ProfileID)
		}
	}
	if len(candidates) == 0 {
		return assistant.ModelReply{}, fmt.Errorf("%w: every agent in the panel failed", assistant.ErrModelFailed)
	}
	if len(candidates) == 1 {
		return assistant.ModelReply{Text: candidates[0].Text, ProfileID: candidates[0].ProfileID, Panel: panel}, nil
	}

	merged, mergeErr := m.engine.Route(ctx, aiconnect.Request{
		System:    "You are the coordinating agent for Omnibot Buddy. Merge the candidate answers into one answer for the operator. Use only figures and facts that appear in the candidates or their workspace context; never add a number. Where candidates disagree, say which claim is unsupported. Be concise.",
		Prompt:    panelSynthesisPrompt(request.Prompt, candidates),
		MaxTokens: 1200,
	})
	if mergeErr != nil || merged == nil || merged.Response == nil || strings.TrimSpace(merged.Response.Text) == "" {
		// Synthesis is best-effort: the first successful candidate is still a real
		// answer, and the panel list shows every model that was consulted.
		return assistant.ModelReply{Text: candidates[0].Text, ProfileID: candidates[0].ProfileID, Panel: panel}, nil
	}
	return assistant.ModelReply{
		Text:        merged.Response.Text,
		ProfileID:   merged.ProfileID,
		Model:       merged.Response.Model,
		Panel:       panel,
		Synthesized: true,
	}, nil
}

func panelSynthesisPrompt(original string, candidates []aiconnect.AgentOutput) string {
	var sb strings.Builder
	sb.WriteString("Operator request:\n")
	sb.WriteString(original)
	sb.WriteString("\n\nCandidate answers:\n")
	for _, candidate := range candidates {
		fmt.Fprintf(&sb, "\n[%s]\n%s\n", candidate.ProfileID, truncateText(candidate.Text, 2000))
	}
	sb.WriteString("\nReturn one merged answer, then name which candidate supported each key figure.")
	return sb.String()
}

func truncateText(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "…"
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
