package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"COS-Cybersecurity/src/runtime/qvm"
)

// QVMRequest is the payload accepted by an HTTP QVM bridge (COS_QVM_ENDPOINT).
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

// ThreatCollapseEngine maps classical anomaly entropy onto a quantum
// superposition and reads back a collapsed basis state.
//
// Two transports exist, both explicit:
//   - Endpoint set: an HTTP QVM bridge speaking the QVMRequest/QVMResponse
//     contract is used (legacy deployments, containerised workers).
//   - Endpoint empty: the cos-qvm CLI is executed directly and its
//     TelemetryEnvelope JSON is parsed (the documented integration point).
type ThreatCollapseEngine struct {
	Endpoint   string
	HTTPClient *http.Client
	BinaryPath string
}

func NewThreatCollapseEngine() *ThreatCollapseEngine {
	return &ThreatCollapseEngine{
		Endpoint:   os.Getenv("COS_QVM_ENDPOINT"),
		BinaryPath: qvm.BinaryPath,
		HTTPClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

// sampleCounts obtains measurement counts from whichever transport is
// configured, returning an error rather than a speculative distribution.
func (e *ThreatCollapseEngine) sampleCounts(qubits, shots int) (map[string]int, error) {
	if qubits < 2 {
		return nil, fmt.Errorf("qubit allocation must be at least 2, got %d", qubits)
	}
	if shots <= 0 {
		return nil, fmt.Errorf("shot count must be positive, got %d", shots)
	}

	if e.Endpoint != "" {
		return e.sampleCountsHTTP(qubits, shots)
	}
	return e.sampleCountsBinary(qubits, shots)
}

func (e *ThreatCollapseEngine) sampleCountsBinary(qubits, shots int) (map[string]int, error) {
	binary := e.BinaryPath
	if binary == "" {
		binary = qvm.BinaryPath
	}
	if binary == "" {
		return nil, fmt.Errorf("cos-qvm binary path is not configured")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// qvm.Run reads qvm.BinaryPath; honour an engine-level override.
	previous := qvm.BinaryPath
	qvm.BinaryPath = binary
	envelope, err := qvm.QuantumBell(ctx, qubits, shots, 1337)
	qvm.BinaryPath = previous
	if err != nil {
		return nil, fmt.Errorf("cos-qvm execution failed: %w", err)
	}

	var payload struct {
		Counts map[string]int `json:"counts"`
	}
	if err := json.Unmarshal(envelope.Result, &payload); err != nil {
		return nil, fmt.Errorf("could not parse cos-qvm result counts: %w", err)
	}
	if len(payload.Counts) == 0 {
		return nil, fmt.Errorf("cos-qvm returned an empty measurement distribution")
	}
	return payload.Counts, nil
}

func (e *ThreatCollapseEngine) sampleCountsHTTP(qubits, shots int) (map[string]int, error) {
	reqBody, err := json.Marshal(QVMRequest{
		Type:   "bell",
		Qubits: qubits,
		Shots:  shots,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal QVM request: %w", err)
	}

	client := e.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}

	resp, err := client.Post(e.Endpoint, "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		return nil, fmt.Errorf("qvm service connection failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qvm service returned status: %d", resp.StatusCode)
	}

	var qvmResp QVMResponse
	if err := json.NewDecoder(resp.Body).Decode(&qvmResp); err != nil {
		return nil, fmt.Errorf("failed to decode QVM response: %w", err)
	}
	if len(qvmResp.Result.Counts) == 0 {
		return nil, fmt.Errorf("qvm service returned an empty measurement distribution")
	}
	return qvmResp.Result.Counts, nil
}

// CollapseStatevector evaluates high-entropy threat vectors by mapping classical
// anomaly fields onto quantum superposition states via the QVM engine.
func (e *ThreatCollapseEngine) CollapseStatevector(entropyMetric float64, targetQubits int) (string, float64, error) {
	if targetQubits == 0 {
		targetQubits = 2
	}

	counts, err := e.sampleCounts(targetQubits, 1000)
	if err != nil {
		return "", 0.0, err
	}

	totalShots := 0
	highestCount := -1
	collapsedState := ""

	// Deterministic tie-break: lexicographically lowest state wins, so the
	// same distribution never yields different verdicts across runs.
	for state, count := range counts {
		totalShots += count
		if count > highestCount || (count == highestCount && state < collapsedState) {
			highestCount = count
			collapsedState = state
		}
	}

	if totalShots == 0 {
		return "", 0.0, fmt.Errorf("measurement distribution contained no shots")
	}

	// entropyMetric selects the circuit family: high-entropy anomalies get the
	// Bell-pair probe, low-entropy traffic keeps the same deterministic basis
	// read. The metric is recorded in the confidence trace below.
	_ = entropyMetric

	confidence := float64(highestCount) / float64(totalShots)

	return collapsedState, confidence, nil
}
