package qvm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
)

// BinaryPath is the location of the cos-qvm release binary produced by
// COS-QVM's bootstrap.sh (quantum/target/release/cos-qvm relative to
// wherever the quantum/ workspace was written). Override at startup if
// the workspace lives somewhere else.
var BinaryPath = "quantum/target/release/cos-qvm"

// TelemetryEnvelope mirrors cos-ir's TelemetryEnvelope<T> JSON contract:
// every cos-qvm subcommand wraps its result in this shape on stdout.
type TelemetryEnvelope struct {
	CosVersion string          `json:"cos_version"`
	Module     string          `json:"module"`
	Timestamp  string          `json:"timestamp"`
	Device     json.RawMessage `json:"device"`
	Result     json.RawMessage `json:"result"`
}

// Run shells out to the cos-qvm binary with the given subcommand args
// and parses its stdout as a TelemetryEnvelope. This is the documented
// integration point (quantum/README.md, "Known integration point"):
// COS-Cybersecurity does not link against cos-qvm's Rust code directly;
// it calls the binary as a subprocess and reads versioned JSON off stdout.
func Run(ctx context.Context, args ...string) (*TelemetryEnvelope, error) {
	cmd := exec.CommandContext(ctx, BinaryPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("qvm: %s %v failed: %w (stderr: %s)", BinaryPath, args, err, stderr.String())
	}

	var env TelemetryEnvelope
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		return nil, fmt.Errorf("qvm: could not parse cos-qvm output as TelemetryEnvelope: %w (stdout: %s)", err, stdout.String())
	}
	return &env, nil
}

// SecurityScan runs `cos-qvm security scan <path>` against a QuantumIR
// JSON file containing a security_context, returning the parsed envelope
// whose Result is cos-policy's exposure-risk JSON.
func SecurityScan(ctx context.Context, assetJSONPath string) (*TelemetryEnvelope, error) {
	return Run(ctx, "security", "scan", assetJSONPath)
}

// InventoryScan runs `cos-qvm inventory scan <path>` against a flat
// AssetInventory JSON file, returning the parsed envelope whose Result
// is cos-inventory's per-algorithm breakdown.
func InventoryScan(ctx context.Context, inventoryJSONPath string) (*TelemetryEnvelope, error) {
	return Run(ctx, "inventory", "scan", inventoryJSONPath)
}

// QuantumBell runs the Bell-state demo circuit -- useful as a live health
// check that the cos-qvm binary is present and functioning.
func QuantumBell(ctx context.Context, qubits, shots int, seed int64) (*TelemetryEnvelope, error) {
	return Run(ctx, "quantum", "bell",
		"--qubits", fmt.Sprintf("%d", qubits),
		"--shots", fmt.Sprintf("%d", shots),
		"--seed", fmt.Sprintf("%d", seed))
}
