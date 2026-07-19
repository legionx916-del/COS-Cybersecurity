package health

import (
    "fmt"
    "time"
)

type HealthStatus struct {
    OK      bool
    Reason  string
    Checked string
}

func Check() HealthStatus {
    now := time.Now().UTC().Format(time.RFC3339)

    return HealthStatus{
        OK:      true,
        Reason:  "System nominal",
        Checked: now,
    }
}

func PrintStatus() {
    hs := Check()
    fmt.Printf("COS Health: OK=%v | %s | %s\n",
        hs.OK, hs.Reason, hs.Checked)
}
