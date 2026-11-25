package runtime

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// fakeQVM writes an executable stand-in for cos-qvm that emits a valid
// TelemetryEnvelope, so the subprocess contract is exercised without
// requiring a Rust toolchain.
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

func TestCollapseStatevectorViaBinary(t *testing.T) {
	engine := &ThreatCollapseEngine{
		BinaryPath: fakeQVM(t, `{"counts":{"00":120,"11":880}}`),
	}

	state, confidence, err := engine.CollapseStatevector(0.89, 2)
	if err != nil {
		t.Fatalf("CollapseStatevector returned error: %v", err)
	}

	if state != "11" {
		t.Errorf("collapsed state = %q, want %q", state, "11")
	}

	want := 880.0 / 1000.0
	if confidence < want-1e-9 || confidence > want+1e-9 {
		t.Errorf("confidence = %f, want %f", confidence, want)
	}
}

func TestCollapseStatevectorDeterministicTieBreak(t *testing.T) {
	engine := &ThreatCollapseEngine{
		BinaryPath: fakeQVM(t, `{"counts":{"11":500,"00":500}}`),
	}

	first, _, err := engine.CollapseStatevector(0.5, 2)
	if err != nil {
		t.Fatalf("CollapseStatevector returned error: %v", err)
	}

	for i := 0; i < 20; i++ {
		again, _, err := engine.CollapseStatevector(0.5, 2)
		if err != nil {
			t.Fatalf("CollapseStatevector returned error on run %d: %v", i, err)
		}
		if again != first {
			t.Fatalf("tie-break unstable: %q != %q", again, first)
		}
	}

	if first != "00" {
		t.Errorf("tie-break selected %q, want lexicographically lowest %q", first, "00")
	}
}

func TestCollapseStatevectorViaHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"result":{"counts":{"01":700,"10":300}}}`)
	}))
	defer server.Close()

	engine := &ThreatCollapseEngine{Endpoint: server.URL, HTTPClient: server.Client()}

	state, confidence, err := engine.CollapseStatevector(0.2, 2)
	if err != nil {
		t.Fatalf("CollapseStatevector returned error: %v", err)
	}
	if state != "01" {
		t.Errorf("collapsed state = %q, want %q", state, "01")
	}
	if confidence < 0.699 || confidence > 0.701 {
		t.Errorf("confidence = %f, want 0.7", confidence)
	}
}

func TestCollapseStatevectorMissingBinaryFails(t *testing.T) {
	engine := &ThreatCollapseEngine{BinaryPath: filepath.Join(t.TempDir(), "does-not-exist")}

	if _, _, err := engine.CollapseStatevector(0.9, 2); err == nil {
		t.Fatal("expected an error for a missing cos-qvm binary, got nil")
	}
}

func TestCollapseStatevectorRejectsEmptyDistribution(t *testing.T) {
	engine := &ThreatCollapseEngine{BinaryPath: fakeQVM(t, `{"counts":{}}`)}

	if _, _, err := engine.CollapseStatevector(0.9, 2); err == nil {
		t.Fatal("expected an error for an empty measurement distribution, got nil")
	}
}

func TestCollapseStatevectorRejectsInvalidAllocation(t *testing.T) {
	engine := &ThreatCollapseEngine{BinaryPath: fakeQVM(t, `{"counts":{"0":1}}`)}

	if _, _, err := engine.CollapseStatevector(0.9, 1); err == nil {
		t.Fatal("expected an error for a single-qubit allocation, got nil")
	}
}
