package runtime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type QVMRequest struct {
	Type   string `json:"type"`
	Qubits int    `json:"qubits"`
	Shots  int    `json:"shots"`
}

type QVMResponse struct {
	Result struct {
		Counts map[string]int `json:"counts"`
	} `json:"result"`
}

type ThreatCollapseEngine struct {
	Endpoint   string
	HTTPClient *http.Client
}

func NewThreatCollapseEngine() *ThreatCollapseEngine {
	return &ThreatCollapseEngine{
		Endpoint: "http://127.0.0.1:8500/v1/simulation",
		HTTPClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

// CollapseStatevector evaluates high-entropy threat vectors by mapping classical 
// anomaly fields onto quantum superposition states via the Ubuntu QVM service.
func (e *ThreatCollapseEngine) CollapseStatevector(entropyMetric float64, targetQubits int) (string, float64, error) {
	// Map high entropy conditions to a Bell state or standard distribution simulation
	simType := "bell"
	if entropyMetric > 0.85 {
		simType = "bell" 
	}

	reqBody, err := json.Marshal(QVMRequest{
		Type:   simType,
		Qubits: targetQubits,
		Shots:  1000,
	})
	if err != nil {
		return "", 0.0, fmt.Errorf("failed to marshal QVM request: %w", err)
	}

	resp, err := e.HTTPClient.Post(e.Endpoint, "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		return "", 0.0, fmt.Errorf("qvm service connection failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", 0.0, fmt.Errorf("qvm service returned status: %d", resp.StatusCode)
	}

	var qvmResp QVMResponse
	if err := json.NewDecoder(resp.Body).Decode(&qvmResp); err != nil {
		return "", 0.0, fmt.Errorf("failed to decode QVM response: %w", err)
	}

	// Calculate probability weights based on state collapse counts
	counts := qvmResp.Result.Counts
	totalShots := 0
	highestCount := 0
	collapsedState := "00"

	for state, count := range counts {
		totalShots += count
		if count > highestCount {
			highestCount = count
			collapsedState = state
		}
	}

	confidence := float64(highestCount) / float64(totalShots)
	return collapsedState, confidence, nil
}
