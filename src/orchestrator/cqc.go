package orchestrator

import (
    "fmt"
    "time"

    "COS-Cybersecurity/src/ipc"
    "COS-Cybersecurity/src/pfvs"
    "COS-Cybersecurity/src/wal"
    "COS-Cybersecurity/src/meshguard"
)

type CQCOrchestrator struct{}

func New() *CQCOrchestrator {
    return &CQCOrchestrator{}
}

func (o *CQCOrchestrator) Execute(eventID string) {
    tStart := time.Now().UTC()

    // 1. Classical → Quantum (IPC dispatch)
    req := &ipc.QuantumRequest{
        EventID:   eventID,
        Payload:   "quantum-job",
        Timestamp: tStart.Format(time.RFC3339),
    }

    resp, err := ipc.SendToSandbox(req)
    tSandboxDone := time.Now().UTC()
    if err != nil {
        fmt.Println("CQC IPC error:", err)
        return
    }

    // 2. Quantum → Classical (PFVS validation)
    vr, err := pfvs.VerifyQuantumResult(resp.EventID, resp.Result)
    tPFVSDone := time.Now().UTC()
    if err != nil {
        fmt.Println("CQC PFVS error:", err)
        return
    }
    if !vr.Valid {
        fmt.Println("CQC PFVS rejected:", vr.Reason)
        return
    }

    // 3. Classical commit (WAL append)
    entry := &wal.WALEntry{
        EventID:   vr.EventID,
        Hash:      vr.Hash,
        Result:    resp.Result,
        Timestamp: time.Now().UTC().Format(time.RFC3339),
    }

    if err := wal.Append(entry); err != nil {
        fmt.Println("CQC WAL error:", err)
        return
    }
    tWALDone := time.Now().UTC()

    // 4. MeshGuard latency invariants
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
        fmt.Printf("CQC MeshGuard violation for %s: %s\n", report.EventID, report.Reason)
    } else {
        fmt.Printf("CQC MeshGuard OK for %s: total=%s\n", report.EventID, report.Total)
    }
}
