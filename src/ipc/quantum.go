package ipc

type QuantumRequest struct {
    EventID   string
    Payload   string
    Timestamp string
    SandboxID string
}

type QuantumResponse struct {
    EventID string
    Result  string
}

func SendToSandbox(req *QuantumRequest) (*QuantumResponse, error) {
    // Stub: pretend quantum job succeeded
    return &QuantumResponse{
        EventID: req.EventID,
        Result:  "quantum-ok",
    }, nil
}
