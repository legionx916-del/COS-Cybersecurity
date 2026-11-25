package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
)

type Proposal struct {
	TenantID  string                 `json:"tenant_id"`
	Changeset map[string]interface{} `json:"changeset"`
}

type Response struct {
	Verified  bool   `json:"verified"`
	Signature string `json:"signature,omitempty"`
	Trace     string `json:"trace,omitempty"`
}

// secretKeyEnv names the variable holding the trusted HMAC key. The previous
// implementation compiled a literal key into the binary, which meant anyone
// with the repository could forge signed changesets.
const secretKeyEnv = "COS_CORE_HMAC_SECRET"

const minSecretKeyBytes = 32

var secretKey = loadSecretKey()

func loadSecretKey() []byte {
	key := os.Getenv(secretKeyEnv)
	if key == "" {
		log.Fatalf("Critical: %s is not set; refusing to start with an unauthenticated signing key", secretKeyEnv)
	}
	if len(key) < minSecretKeyBytes {
		log.Fatalf("Critical: %s must be at least %d bytes", secretKeyEnv, minSecretKeyBytes)
	}
	return []byte(key)
}

func generateSignature(payload []byte) string {
	mac := hmac.New(sha256.New, secretKey)
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func handleProposal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var prop Proposal
	err := json.NewDecoder(r.Body).Decode(&prop)
	if err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	var isViolated bool
	var traceReason string
	if rules, exists := prop.Changeset["rules"].([]interface{}); exists {
		for _, rule := range rules {
			if ruleStr, ok := rule.(string); ok && ruleStr == "disable-dns-blocking" {
				isViolated = true
				traceReason = "VIOLATION: Invariant violation: Attempted to drop tenant boundary protection."
				break
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if isViolated {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(Response{
			Verified: false,
			Trace:    traceReason,
		})
		return
	}
	rawPayload, _ := json.Marshal(prop)
	sig := generateSignature(rawPayload)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Response{
		Verified:  true,
		Signature: sig,
	})
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/core/validate/proposal", handleProposal)

	addr := ":8081"
	if port := os.Getenv("PORT"); port != "" {
		addr = ":" + port
	}

	log.Printf("core-cos governance service listening on %s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("Critical: governance listener failed: %v", err)
	}
}
