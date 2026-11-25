package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"

	"COS-Cybersecurity/src/runtime"
)

type ThreatPayload struct {
	Entropy        float64 `json:"entropy"`
	Qubits         int     `json:"qubits"`
	CapabilityGate bool    `json:"capability_gate"`
	LeaseActive    bool    `json:"lease_active"`
}

func main() {
	expectedKey := os.Getenv("AUTH_KEY")
	if expectedKey == "" {
		log.Fatal("Fatal Error: AUTH_KEY environment variable is missing.")
	}

	utvcEngine := runtime.NewUTVCEngine()

	http.HandleFunc("/evaluate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		clientKey := r.Header.Get("X-Auth-Token")
		if clientKey == "" || clientKey != expectedKey {
			fmt.Println("[Security Alert] Unauthorized access attempt blocked on /evaluate")
			http.Error(w, "Unauthorized framework access", http.StatusUnauthorized)
			return
		}

		var payload ThreatPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "Malformed request body", http.StatusBadRequest)
			return
		}

		if payload.Qubits == 0 {
			payload.Qubits = 2
		}

		fmt.Printf("[Trace Log] Processing threat vector - Entropy: %.2f, Gating: %t\n", payload.Entropy, payload.CapabilityGate)

		decision, err := utvcEngine.Unify(payload.Entropy, payload.Qubits, payload.CapabilityGate, payload.LeaseActive)
		if err != nil {
			fmt.Printf("[Trace Failure] U-TVC alignment crashed: %v\n", err)
			http.Error(w, fmt.Sprintf("Internal processing failure: %v", err), http.StatusInternalServerError)
			return
		}

		fmt.Printf("[Trace Decision] Final Action: %s [Quantum Prior: %.4f]\n", decision.FinalAction, decision.QuantumWeight)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(decision)
	})

	port := 8501
	if envPort := os.Getenv("PORT"); envPort != "" {
		if p, err := strconv.Atoi(envPort); err == nil {
			port = p
		}
	}

	fmt.Printf("[Orchestrator Core] Core framework online. Listening on port %d...\n", port)
	if err := http.ListenAndServe(fmt.Sprintf(":%d", port), nil); err != nil {
		log.Fatalf("Failed to bind orchestrator listener: %v", err)
	}
}
