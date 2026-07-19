package handlers

import (
    "fmt"
    "time"

    "COS-Cybersecurity/src/ipc"
)

func RunQuantumJob(eventID string) {
    req := &ipc.QuantumRequest{
        EventID:   eventID,
        Payload:   "quantum-job",
        Timestamp: time.Now().UTC().Format(time.RFC3339),
    }

    resp, err := ipc.SendToSandbox(req)
    if err != nil {
        fmt.Println("IPC error:", err)
        return
    }

    fmt.Println("Quantum result:", resp.Result)
}
