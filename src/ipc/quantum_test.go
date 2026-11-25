package ipc

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"COS-Cybersecurity/src/runtime/qvm"
)

func fakeQVM(t *testing.T, resultJSON string) string {
	t.Helper()

	dir := t.TempDir()
	path := filepath.Join(dir, "cos-qvm")
	script := fmt.Sprintf(`#!/bin/sh
cat <<'EOF'
{"cos_version":"0.4.0","module":"simulation-engine","timestamp":"local","device":{"architecture":"x86_64"},"result":%s}
EOF
`, resultJSON)

	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("writing fake cos-qvm: %v", err)
	}
	return path
}

func withBinaryPath(t *testing.T, path string) {
	t.Helper()
	previous := qvm.BinaryPath
	qvm.BinaryPath = path
	t.Cleanup(func() { qvm.BinaryPath = previous })
}

func TestSendToSandboxReturnsRealTelemetry(t *testing.T) {
	withBinaryPath(t, fakeQVM(t, `{"counts":{"00":512,"11":512}}`))

	resp, err := SendToSandbox(&QuantumRequest{EventID: "EVT-TEST-1"})
	if err != nil {
		t.Fatalf("SendToSandbox returned error: %v", err)
	}

	if resp.EventID != "EVT-TEST-1" {
		t.Errorf("EventID = %q, want EVT-TEST-1", resp.EventID)
	}
	if resp.Module != "simulation-engine" {
		t.Errorf("Module = %q, want simulation-engine", resp.Module)
	}
	if resp.CosVersion != "0.4.0" {
		t.Errorf("CosVersion = %q, want 0.4.0", resp.CosVersion)
	}
	if resp.Device != "x86_64" {
		t.Errorf("Device = %q, want x86_64", resp.Device)
	}
	if resp.Result == "" || resp.Result == "quantum-ok" {
		t.Errorf("Result = %q, expected real cos-qvm result JSON", resp.Result)
	}
}

func TestSendToSandboxPropagatesFailure(t *testing.T) {
	withBinaryPath(t, filepath.Join(t.TempDir(), "missing-cos-qvm"))

	resp, err := SendToSandbox(&QuantumRequest{EventID: "EVT-TEST-2"})
	if err == nil {
		t.Fatalf("expected an error for a missing binary, got response %#v", resp)
	}
}

func TestSendToSandboxRejectsNilRequest(t *testing.T) {
	if _, err := SendToSandbox(nil); err == nil {
		t.Fatal("expected an error for a nil request, got nil")
	}
}

func TestSeedForEventIsStable(t *testing.T) {
	a := seedForEvent("EVT-ALPHA")
	b := seedForEvent("EVT-ALPHA")
	c := seedForEvent("EVT-BETA")

	if a != b {
		t.Errorf("seed not stable: %d != %d", a, b)
	}
	if a == c {
		t.Error("distinct event IDs produced the same seed")
	}
}
