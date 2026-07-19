package security

import (
    "fmt"
    "strings"
    "time"
)

type ThreatReport struct {
    EventID string
    Score   int
    Verdict string
    Reason  string
}

func Analyze(eventID string, payload string) ThreatReport {
    score := 0
    reason := "OK"

    if strings.Contains(strings.ToLower(payload), "inject") {
        score += 40
        reason = "Possible injection attempt"
    }

    if strings.Contains(strings.ToLower(payload), "override") {
        score += 30
        reason = "Possible override attempt"
    }

    if len(payload) > 2048 {
        score += 20
        reason = "Payload unusually large"
    }

    if time.Now().UTC().Hour() < 3 {
        score += 10
        reason = "Suspicious execution time window"
    }

    verdict := "ALLOW"
    if score >= 50 {
        verdict = "BLOCK"
    }

    return ThreatReport{
        EventID: eventID,
        Score:   score,
        Verdict: verdict,
        Reason:  reason,
    }
}

func Enforce(report ThreatReport) bool {
    if report.Verdict == "BLOCK" {
        fmt.Printf("SecurityPlane BLOCKED event %s: %s (score=%d)\n",
            report.EventID, report.Reason, report.Score)
        return false
    }

    fmt.Printf("SecurityPlane ALLOWED event %s (score=%d)\n",
        report.EventID, report.Score)
    return true
}
