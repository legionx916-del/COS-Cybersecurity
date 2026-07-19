package heartbeat

import (
    "fmt"
    "time"
)

func Start() {
    go func() {
        for {
            fmt.Printf("COS Heartbeat: %s\n",
                time.Now().UTC().Format(time.RFC3339))
            time.Sleep(5 * time.Second)
        }
    }()
}
