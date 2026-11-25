package ipc

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"time"

	"COS-Cybersecurity/src/runtime/qvm"
)

type QuantumRequest struct {
	EventID   string
	Payload   string
	Timestamp string
	SandboxID string
}

// QuantumResponse carries the cos-qvm TelemetryEnvelope fields back to the
// caller. Result is the verbatim result JSON emitted by cos-qvm.
type QuantumResponse struct {
	EventID    string
	Result     string
	Module     string
	CosVersion string
	Device     string
}

const (
	defaultQuantumQubits = 2
	defaultQuantumShots  = 1024
	quantumTimeout       = 20 * time.Second
)

// seedForEvent derives a reproducible simulation seed from the event ID so a
// replayed event produces the same measurement distribution.
func seedForEvent(eventID string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(eventID))
	return int64(h.Sum64() & 0x7fffffffffffffff)
}

// SendToSandbox executes the requested quantum job on the cos-qvm engine.
//
// It previously returned a hardcoded "quantum-ok" without doing any work. It
// now shells out to the cos-qvm CLI (the documented integration point in
// quantum/README.md) and surfaces real failures instead of a fake success.
func SendToSandbox(req *QuantumRequest) (*QuantumResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("ipc: nil quantum request")
	}
	if qvm.BinaryPath == "" {
		return nil, fmt.Errorf("ipc: cos-qvm binary path is not configured")
	}

	ctx, cancel := context.WithTimeout(context.Background(), quantumTimeout)
	defer cancel()

	envelope, err := qvm.QuantumBell(ctx, defaultQuantumQubits, defaultQuantumShots, seedForEvent(req.EventID))
	if err != nil {
		return nil, fmt.Errorf("ipc: quantum execution failed: %w", err)
	}

	var device struct {
		Architecture string `json:"architecture"`
	}
	_ = json.Unmarshal(envelope.Device, &device)

	return &QuantumResponse{
		EventID:    req.EventID,
		Result:     string(envelope.Result),
		Module:     envelope.Module,
		CosVersion: envelope.CosVersion,
		Device:     device.Architecture,
	}, nil
}
