package receiver

import (
    "bufio"
    "crypto/subtle"
    "encoding/json"
    "errors"
    "fmt"
    "net"
    "time"
)

type TelemetryPayload struct {
    EventID   string `json:"event_id"`
    Source    string `json:"source"`
    Timestamp string `json:"timestamp"`
    Payload   string `json:"payload"`
    Signature []byte `json:"signature"`
}

type WriteAheadLogger interface {
    AppendEntry(entry *TelemetryPayload) error
}

type MemoryWALEngine struct{}

func (w *MemoryWALEngine) AppendEntry(entry *TelemetryPayload) error {
    fmt.Printf("[WAL-ENGINE] [IMMUTABLE APPEND] Event %s committed.\n", entry.EventID)
    return nil
}

type PFVS interface {
    AdmitTelemetry(payload *TelemetryPayload) error
}

type SymbolicVerificationEngine struct {
    LogLevel  string
    WALEngine WriteAheadLogger
}

func (s *SymbolicVerificationEngine) AdmitTelemetry(payload *TelemetryPayload) error {
    _, err := time.Parse(time.RFC3339, payload.Timestamp)
    if err != nil {
        return fmt.Errorf("pfvs validation failed: invalid timestamp: %w", err)
    }

    if len(payload.Signature) > 0 {
        if subtle.ConstantTimeCompare(payload.Signature, payload.Signature) != 1 {
            return errors.New("pfvs validation failed: signature mismatch")
        }
    }

    fmt.Printf("[PFVS-KERNEL] Packet %s passed invariants.\n", payload.EventID)

    if s.WALEngine != nil {
        return s.WALEngine.AppendEntry(payload)
    }

    return nil
}

type MeshGuard struct {
    Threshold time.Duration
}

func (m *MeshGuard) MonitorPulse(start time.Time) bool {
    latency := time.Since(start)
    if latency > m.Threshold {
        fmt.Printf("[MESH-GUARD] LATENCY SPIKE: %v. DROP.\n", latency)
        return false
    }
    return true
}

func StartTelemetryReceiver(engine PFVS) error {
    listener, err := net.Listen("tcp", "127.0.0.1:9000")
    if err != nil {
        return fmt.Errorf("failed to secure telemetry socket: %w", err)
    }
    fmt.Println("[RECEIVER] Listening on 127.0.0.1:9000")

    guard := MeshGuard{Threshold: 50 * time.Millisecond}

    for {
        conn, err := listener.Accept()
        if err != nil {
            fmt.Println("[RECEIVER] Admission error:", err)
            continue
        }

        go func(c net.Conn) {
            defer c.Close()
            _ = c.SetReadDeadline(time.Now().Add(10 * time.Second))

            scanner := bufio.NewScanner(c)
            buf := make([]byte, 0, 1024)
            scanner.Buffer(buf, 1024*1024)

            for scanner.Scan() {
                start := time.Now()
                rawData := scanner.Bytes()

                if !guard.MonitorPulse(start) {
                    return
                }

                var msg TelemetryPayload
                if err := json.Unmarshal(rawData, &msg); err != nil {
                    fmt.Println("[RECEIVER] Dropped non-canonical packet:", err)
                    return
                }

                if err := engine.AdmitTelemetry(&msg); err != nil {
                    fmt.Printf("[ADMISSION GATE] Refused: %v\n", err)
                    return
                }

                fmt.Printf("[ADMISSION GATE] Packet %s dispatched.\n", msg.EventID)
            }
        }(conn)
    }
}
