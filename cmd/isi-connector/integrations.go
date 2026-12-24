package main

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"COS-Cybersecurity/runtime/toolfabric"
)

// registerIntegrations mounts the Tool Fabric. It is an execution surface, not
// an assistant: the planner may read its state, but every external action is
// scoped, and sensitive actions wait for a human approval.
func (s *server) registerIntegrations(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/workspaces/{ws}/integrations", s.handleIntegrations)
	mux.HandleFunc("POST /v1/workspaces/{ws}/integrations", s.handleConnectIntegration)
	mux.HandleFunc("POST /v1/workspaces/{ws}/integrations/{id}/credentials", s.handleIntegrationCredential)
	mux.HandleFunc("DELETE /v1/workspaces/{ws}/integrations/{id}/credentials", s.handleIntegrationRevoke)
	mux.HandleFunc("POST /v1/workspaces/{ws}/integrations/{id}/test", s.handleIntegrationTest)
	mux.HandleFunc("POST /v1/workspaces/{ws}/integrations/{id}/negotiate", s.handleIntegrationNegotiate)
	mux.HandleFunc("POST /v1/workspaces/{ws}/integrations/prepare", s.handleIntegrationPrepare)
	mux.HandleFunc("GET /v1/workspaces/{ws}/integrations/receipts/{id}/verify", s.handleIntegrationVerify)
	mux.HandleFunc("POST /v1/workspaces/{ws}/integrations/actions", s.handleIntegrationAction)
	mux.HandleFunc("POST /v1/workspaces/{ws}/integrations/actions/{id}/approve", s.handleIntegrationApprove)
	mux.HandleFunc("POST /v1/workspaces/{ws}/integrations/actions/{id}/reject", s.handleIntegrationReject)
	mux.HandleFunc("POST /v1/workspaces/{ws}/integrations/actions/{id}/execute", s.handleIntegrationExecute)
	mux.HandleFunc("GET /v1/workspaces/{ws}/integrations/receipts", s.handleIntegrationReceipts)
	mux.HandleFunc("GET /v1/workspaces/{ws}/integrations/actions", s.handleIntegrationActions)
}

func (s *server) integrationService(w http.ResponseWriter, workspace string) (*toolfabric.Service, bool) {
	if s.tools == nil {
		reason := "the tool fabric store is unavailable"
		if s.toolsErr != nil {
			reason = reason + ": " + s.toolsErr.Error()
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": reason})
		return nil, false
	}
	if _, ok := s.workspaceService(w, workspace); !ok {
		return nil, false
	}
	service, err := s.tools.Service(workspace)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "tool fabric store: " + err.Error()})
		return nil, false
	}
	return service, true
}

func integrationErrorStatus(err error) int {
	switch {
	case errors.Is(err, toolfabric.ErrInvalidRequest):
		return http.StatusBadRequest
	case errors.Is(err, toolfabric.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, toolfabric.ErrScopeMissing), errors.Is(err, toolfabric.ErrCredentialMissing):
		return http.StatusConflict
	case errors.Is(err, toolfabric.ErrApprovalRequired), errors.Is(err, toolfabric.ErrActionNotApproved):
		return http.StatusConflict
	case errors.Is(err, toolfabric.ErrApprovalExpired):
		return http.StatusGone
	case errors.Is(err, toolfabric.ErrRateLimited), errors.Is(err, toolfabric.ErrCircuitOpen), errors.Is(err, toolfabric.ErrBlocked):
		return http.StatusTooManyRequests
	}
	return http.StatusInternalServerError
}

func writeIntegrationError(w http.ResponseWriter, err error) {
	writeJSON(w, integrationErrorStatus(err), map[string]any{"error": err.Error()})
}

func (s *server) handleIntegrations(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	connectors, err := service.Connectors()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	catalogs := map[string]any{}
	for _, connector := range connectors {
		if catalog, err := service.ActionCatalog(connector.ID); err == nil {
			catalogs[connector.ID] = catalog
		}
	}
	receipts, _ := service.Receipts()
	actions, _ := service.Actions()
	pending := []toolfabric.Action{}
	for _, action := range actions {
		if action.Status == toolfabric.StatusPending || action.Status == toolfabric.StatusApproved {
			pending = append(pending, action)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace":  workspace,
		"connectors": connectors,
		"catalogs":   catalogs,
		"receipts":   truncateReceipts(receipts, 40),
		"pending":    pending,
		"policy": map[string]any{
			"read":         "runs immediately",
			"sensitive":    "requires explicit approval before execution",
			"secrets":      "user-supplied; stored encrypted per workspace; never returned by the API or included in receipts",
			"external_run": "no autonomous external execution without approval",
			"negotiation":  "an adapter's operations are negotiated against the declared scopes before activation",
			"prepare":      "describes the request without contacting the provider",
			"receipts":     "signed per workspace; SUCCEEDED, FAILED, REJECTED, PENDING_APPROVAL or UNKNOWN",
		},
	})
}

func truncateReceipts(receipts []toolfabric.Receipt, limit int) []toolfabric.Receipt {
	if len(receipts) <= limit {
		return receipts
	}
	return receipts[:limit]
}

type connectIntegrationRequest struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Kind       string            `json:"kind"`
	BaseURL    string            `json:"base_url"`
	AuthType   string            `json:"auth_type"`
	AuthHeader string            `json:"auth_header"`
	Scopes     []string          `json:"scopes"`
	Config     map[string]string `json:"config"`
}

func (s *server) handleConnectIntegration(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	var payload connectIntegrationRequest
	if err := decodeJSON(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	connector, err := service.Connect(toolfabric.Connector{
		ID:         payload.ID,
		Name:       payload.Name,
		Kind:       payload.Kind,
		BaseURL:    payload.BaseURL,
		AuthType:   payload.AuthType,
		AuthHeader: payload.AuthHeader,
		Scopes:     payload.Scopes,
		Config:     payload.Config,
	}, s.avatarActor(r))
	if err != nil {
		writeIntegrationError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"connector": connector})
}

func (s *server) handleIntegrationNegotiate(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	connector, negotiation, err := service.Negotiate(r.PathValue("id"))
	if err != nil {
		writeIntegrationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connector": connector, "negotiation": negotiation})
}

func (s *server) handleIntegrationPrepare(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	var payload integrationActionRequest
	if err := decodeJSON(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if strings.TrimSpace(payload.ConnectorID) == "" || strings.TrimSpace(payload.Action) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "connector_id and action are required"})
		return
	}
	preview, err := service.Prepare(payload.ConnectorID, payload.Action, payload.Params)
	if err != nil {
		writeIntegrationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preview": preview, "executed": false})
}

func (s *server) handleIntegrationVerify(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	receipt, valid, reason, err := service.VerifyReceiptByID(r.PathValue("id"))
	if err != nil {
		writeIntegrationError(w, err)
		return
	}
	status := http.StatusOK
	if !valid {
		status = http.StatusConflict
	}
	writeJSON(w, status, map[string]any{
		"receipt":    receipt,
		"verified":   valid,
		"reason":     reason,
		"checked_at": time.Now().UTC(),
	})
}

type integrationCredentialRequest struct {
	Secret string `json:"secret"`
}

func (s *server) handleIntegrationCredential(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	var payload integrationCredentialRequest
	if err := decodeJSON(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	connector, err := service.SetCredential(r.PathValue("id"), payload.Secret, s.avatarActor(r))
	if err != nil {
		writeIntegrationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connector": connector, "credential_set": true})
}

func (s *server) handleIntegrationRevoke(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	connector, err := service.RevokeCredential(r.PathValue("id"), s.avatarActor(r))
	if err != nil {
		writeIntegrationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connector": connector, "credential_set": false})
}

func (s *server) handleIntegrationTest(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	receipt, err := service.Test(r.Context(), r.PathValue("id"), s.avatarActor(r))
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "receipt": receipt})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"receipt": receipt})
}

type integrationActionRequest struct {
	Action         string            `json:"action"`
	Params         map[string]string `json:"params"`
	IdempotencyKey string            `json:"idempotency_key"`
	ConnectorID    string            `json:"connector_id"`
}

func (s *server) handleIntegrationAction(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	var payload integrationActionRequest
	if err := decodeJSON(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if strings.TrimSpace(payload.ConnectorID) == "" || strings.TrimSpace(payload.Action) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "connector_id and action are required"})
		return
	}
	action, receipt, err := service.Execute(r.Context(), payload.ConnectorID, payload.Action, payload.Params, payload.IdempotencyKey, s.avatarActor(r))
	if errors.Is(err, toolfabric.ErrApprovalRequired) {
		writeJSON(w, http.StatusAccepted, map[string]any{
			"approval_required": true,
			"action":            action,
			"execution_status":  toolfabric.ExecPending,
			"message":           "this action needs explicit approval before it can run",
		})
		return
	}
	if err != nil {
		status := integrationErrorStatus(err)
		if status == http.StatusInternalServerError {
			status = http.StatusBadGateway
		}
		writeJSON(w, status, map[string]any{"error": err.Error(), "action": action, "receipt": receipt})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"action": action, "receipt": receipt})
}

func (s *server) handleIntegrationApprove(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	action, err := service.Approve(r.PathValue("id"), s.avatarActor(r))
	if err != nil {
		writeIntegrationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"action": action})
}

func (s *server) handleIntegrationReject(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	action, err := service.Reject(r.PathValue("id"), s.avatarActor(r))
	if err != nil {
		writeIntegrationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"action": action})
}

func (s *server) handleIntegrationExecute(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	action, receipt, err := service.ExecuteApproved(r.Context(), r.PathValue("id"), s.avatarActor(r))
	if err != nil {
		status := integrationErrorStatus(err)
		if status == http.StatusInternalServerError {
			status = http.StatusBadGateway
		}
		writeJSON(w, status, map[string]any{"error": err.Error(), "action": action, "receipt": receipt})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"action": action, "receipt": receipt})
}

func (s *server) handleIntegrationReceipts(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	receipts, err := service.Receipts()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspace": workspace, "receipts": receipts})
}

func (s *server) handleIntegrationActions(w http.ResponseWriter, r *http.Request) {
	workspace := r.PathValue("ws")
	service, ok := s.integrationService(w, workspace)
	if !ok {
		return
	}
	actions, err := service.Actions()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspace": workspace, "actions": actions})
}
