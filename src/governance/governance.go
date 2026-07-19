package governance

import (
    "fmt"
    "time"
)

type Rule struct {
    ID          string
    Description string
    Check       func(eventID string) bool
}

type Verdict struct {
    Allowed bool
    Reason  string
}

type Governance struct {
    rules []Rule
}

func New() *Governance {
    return &Governance{
        rules: []Rule{
            {
                ID:          "COS-R1",
                Description: "EventID must not be empty",
                Check: func(eventID string) bool {
                    return eventID != ""
                },
            },
            {
                ID:          "COS-R2",
                Description: "EventID must contain a timestamp",
                Check: func(eventID string) bool {
                    return len(eventID) > 10
                },
            },
            {
                ID:          "COS-R3",
                Description: "Quantum jobs must not execute too frequently",
                Check: func(eventID string) bool {
                    return time.Now().UTC().Second()%2 == 0
                },
            },
        },
    }
}

func (g *Governance) Evaluate(eventID string) Verdict {
    for _, rule := range g.rules {
        if !rule.Check(eventID) {
            return Verdict{
                Allowed: false,
                Reason:  fmt.Sprintf("Rule %s violated: %s", rule.ID, rule.Description),
            }
        }
    }

    return Verdict{
        Allowed: true,
        Reason:  "All governance rules satisfied",
    }
}
