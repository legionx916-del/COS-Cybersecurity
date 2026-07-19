package meshguard

import (
    "fmt"
    "time"
)

type LatencyBudget struct {
    MaxEndToEnd time.Duration
    MaxSandbox  time.Duration
    MaxPFVS     time.Duration
    MaxWAL      time.Duration
}

type LatencyReport struct {
    EventID      string
    Total        time.Duration
    Sandbox      time.Duration
    PFVS         time.Duration
    WAL          time.Duration
    Budget       LatencyBudget
    WithinBudget bool
    Reason       string
}

func CheckLatency(
    eventID string,
    tStart time.Time,
    tSandboxDone time.Time,
    tPFVSDone time.Time,
    tWALDone time.Time,
    budget LatencyBudget,
) *LatencyReport {

    total := tWALDone.Sub(tStart)
    sandbox := tSandboxDone.Sub(tStart)
    pfvs := tPFVSDone.Sub(tSandboxDone)
    wal := tWALDone.Sub(tPFVSDone)

    within := true
    reason := "OK"

    if total > budget.MaxEndToEnd {
        within = false
        reason = fmt.Sprintf("end-to-end latency %s exceeds budget %s", total, budget.MaxEndToEnd)
    } else if sandbox > budget.MaxSandbox {
        within = false
        reason = fmt.Sprintf("sandbox latency %s exceeds budget %s", sandbox, budget.MaxSandbox)
    } else if pfvs > budget.MaxPFVS {
        within = false
        reason = fmt.Sprintf("PFVS latency %s exceeds budget %s", pfvs, budget.MaxPFVS)
    } else if wal > budget.MaxWAL {
        within = false
        reason = fmt.Sprintf("WAL latency %s exceeds budget %s", wal, budget.MaxWAL)
    }

    return &LatencyReport{
        EventID:      eventID,
        Total:        total,
        Sandbox:      sandbox,
        PFVS:         pfvs,
        WAL:          wal,
        Budget:       budget,
        WithinBudget: within,
        Reason:       reason,
    }
}
