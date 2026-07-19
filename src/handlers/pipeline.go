package handlers

import (
    "fmt"
    "time"

    "COS-Cybersecurity/src/ipc"
    "COS-Cybersecurity/src/pfvs"
    "COS-Cybersecurity/src/wal"
    "COS-Cybersecurity/src/meshguard"
)

func RunQuantumPipeline(eventID string) {
    tStart := time.Now().UTC()

    req := &ipc.QuantumRequest{
        EventID:   eventID,
        Payload:   "quantum-job",
        Timestamp: tStart.Format(time.RFC3339),
    }

    resp, err := ipc.SendToSandbox(req)
    tSandboxDone := time.Now().UTC()
    if err != nil {
        fmt.Println("IPC error:", err)
        return
    }

    vr, err := pfvs.VerifyQuantumResult(resp.EventID, resp.Result)
    tPFVSDone := time.Now().UTC()
    if err != nil {
        fmt.Println("PFVS error:", err)
        return
    }
    if !vr.Valid {
        fmt.Println("PFVS rejected:", vr.Reason)
        return
    }

    entry := &wal.WALEntry{
        EventID:   vr.EventID,
        Hash:      vr.Hash,
        Result:    resp.Result,
        Timestamp: time.Now().UTC().Format(time.RFC3339),
    }

    if err := wal.Append(entry); err != nil {
        fmt.Println("WAL error:", err)
        return
    }
    tWALDone := time.Now().UTC()

    budget := meshguard.LatencyBudget{
        MaxEndToEnd: 500 * time.Millisecond,
        MaxSandbox:  200 * time.Millisecond,
        MaxPFVS:     100 * time.Millisecond,
        MaxWAL:      200 * time.Millisecond,
    }

    report := meshguard.CheckLatency(
        eventID,
        tStart,
        tSandboxDone,
        tPFVSDone,
        tWALDone,
        budget,
    )

    if !report.WithinBudget {
        fmt.Printf("MeshGuard violation for %s: %s\n", report.EventID, report.Reason)
    } else {
        fmt.Printf("MeshGuard OK for %s: total=%s\n", report.EventID, report.Total)
    }
}
