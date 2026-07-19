package telemetry

import (
    "bufio"
    "encoding/json"
    "fmt"
    "net"

    "COS-Cybersecurity/src/eventbus"
)

type TelemetryPacket struct {
    EventID   string `json:"event_id"`
    Measure   string `json:"measure"`
    Timestamp string `json:"timestamp"`
}

func StartReceiver(bus *eventbus.Bus) error {
    ln, err := net.Listen("tcp", ":9200")
    if err != nil {
        return fmt.Errorf("telemetry listener failed: %w", err)
    }

    go func() {
        defer ln.Close()
        for {
            conn, err := ln.Accept()
            if err != nil {
                continue
            }
            go handleConnection(conn, bus)
        }
    }()
    return nil
}

func handleConnection(conn net.Conn, bus *eventbus.Bus) {
    defer conn.Close()
    reader := bufio.NewReader(conn)
    for {
        raw, err := reader.ReadBytes('\n')
        if err != nil {
            break
        }

        var packet TelemetryPacket
        if err := json.Unmarshal(raw, &packet); err != nil {
            continue
        }
        
        // Forwarding to logic core
        fmt.Printf("Telemetry received for event: %s\n", packet.EventID)
    }
}
