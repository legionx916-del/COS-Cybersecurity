package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
	"firebase.google.com/go/v4/db"
	"google.golang.org/api/option"

	"COS-Cybersecurity/runtime/consensus"
	"COS-Cybersecurity/runtime/isi"
)

type ExecutionRequest struct {
	CommandPayload string `json:"command_payload"`
}

type SystemStatusResponse struct {
	Status        string                       `json:"status"`
	Receipt       *consensus.GovernanceReceipt `json:"receipt,omitempty"`
	ExecutionLog  string                       `json:"execution_log,omitempty"`
	ErrorMessage  string                       `json:"error_message,omitempty"`
}

type FirebaseServer struct {
	authClient *auth.Client
	dbClient   *db.Client
	engine     *consensus.ConsensusEngine
	isiLayer   *isi.ISIEngine
}

func main() {
	ctx := context.Background()

	config := &firebase.Config{
		ProjectID:   "brain-isi-legion",
		DatabaseURL: "https://brain-isi-legion-default-rtdb.firebaseio.com",
	}

	opt := option.WithCredentialsFile("serviceAccountKey.json")
	app, err := firebase.NewApp(ctx, config, opt)
	if err != nil {
		log.Fatalf("Critical: Failed to initialize Firebase App: %v", err)
	}

	authClient, err := app.Auth(ctx)
	if err != nil {
		log.Fatalf("Critical: Failed to initialize Auth Client: %v", err)
	}

	dbClient, err := app.Database(ctx)
	if err != nil {
		log.Fatalf("Critical: Failed to initialize Realtime Database Client: %v", err)
	}

	server := &FirebaseServer{
		authClient: authClient,
		dbClient:   dbClient,
		engine:     consensus.NewConsensusEngine(0.85),
		isiLayer:   isi.NewISIEngine(),
	}

	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"online","engine":"COS Firebase Active"}`))
	})

	http.HandleFunc("/api/v1/execute", server.authenticateRequest(server.handleExecution))

	log.Println("COS Orchestrator running Firebase secure execution plane on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}

func (s *FirebaseServer) authenticateRequest(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		authHeader := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(SystemStatusResponse{Status: "REJECTED", ErrorMessage: "Missing or invalid Authorization header"})
			return
		}

		idToken := strings.TrimPrefix(authHeader, "Bearer ")
		token, err := s.authClient.VerifyIDToken(r.Context(), idToken)
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(SystemStatusResponse{Status: "REJECTED", ErrorMessage: fmt.Sprintf("Cryptographic token verification failed: %v", err)})
			return
		}

		ctx := context.WithValue(r.Context(), "uid", token.UID)
		next.ServeHTTP(w, r.WithContext(ctx))
	}
}

func (s *FirebaseServer) handleExecution(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(SystemStatusResponse{Status: "REJECTED", ErrorMessage: "Method Not Allowed"})
		return
	}

	uid, ok := r.Context().Value("uid").(string)
	if !ok {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(SystemStatusResponse{Status: "CRITICAL_FAILURE", ErrorMessage: "Failed to resolve authenticated identity state"})
		return
	}

	var req ExecutionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(SystemStatusResponse{Status: "REJECTED", ErrorMessage: "Invalid Payload Structural Format"})
		return
	}

	proposals := []consensus.AgentProposal{
		{AgentID: "Agent-Alpha-Local", Payload: req.CommandPayload, Confidence: 0.94},
		{AgentID: "Agent-Beta-Validator", Payload: req.CommandPayload, Confidence: 0.91},
	}

	receipt, err := s.engine.EvaluateProposals(r.Context(), proposals)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(SystemStatusResponse{Status: "CRITICAL_FAILURE", ErrorMessage: err.Error()})
		return
	}

	ref := s.dbClient.NewRef(fmt.Sprintf("users/%s/telemetry/receipts", uid))
	if _, rtdbErr := ref.Push(r.Context(), receipt); rtdbErr != nil {
		log.Printf("Telemetry warning: Could not commit receipt to Firebase: %v", rtdbErr)
	}

	execLog, err := s.isiLayer.ExecuteVerifiedState(r.Context(), receipt)
	if err != nil {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(SystemStatusResponse{Status: "GOVERNANCE_BLOCKED", Receipt: receipt, ErrorMessage: err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(SystemStatusResponse{
		Status:       "VERIFIED_AND_EXECUTED",
		Receipt:      receipt,
		ExecutionLog: execLog,
	})
}
