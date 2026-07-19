package wal

import (
    "fmt"
    "os"
    "time"
)

type WALEntry struct {
    EventID   string
    Hash      string
    Result    string
    Timestamp string
}

func Append(entry *WALEntry) error {
    walPath := os.ExpandEnv("$HOME/COS-Cybersecurity/wal/forensic.log")

    os.MkdirAll(os.ExpandEnv("$HOME/COS-Cybersecurity/wal"), 0755)

    f, err := os.OpenFile(walPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
    if err != nil {
        return fmt.Errorf("wal open error: %w", err)
    }
    defer f.Close()

    line := fmt.Sprintf(
        "%s | event=%s | hash=%s | result=%s\n",
        time.Now().UTC().Format(time.RFC3339),
        entry.EventID,
        entry.Hash,
        entry.Result,
    )

    if _, err := f.WriteString(line); err != nil {
        return fmt.Errorf("wal append error: %w", err)
    }

    return nil
}
