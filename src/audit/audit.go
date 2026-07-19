package audit

import (
    "fmt"
    "os"
)

type AuditRecord struct {
    EventID   string
    Action    string
    Timestamp string
}

func Append(rec AuditRecord) error {
    path := os.ExpandEnv("$HOME/COS-Cybersecurity/audit/chain.log")
    os.MkdirAll(os.ExpandEnv("$HOME/COS-Cybersecurity/audit"), 0755)

    f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
    if err != nil {
        return err
    }
    defer f.Close()

    line := fmt.Sprintf("%s | %s | %s\n",
        rec.Timestamp, rec.EventID, rec.Action)

    _, err = f.WriteString(line)
    return err
}
