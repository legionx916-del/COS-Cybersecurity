package crashsentinel

import (
    "fmt"
    "runtime/debug"
    "time"
)

func Guard(fn func()) {
    defer func() {
        if r := recover(); r != nil {
            fmt.Printf("CrashSentinel: panic detected at %s\n", time.Now().UTC().Format(time.RFC3339))
            fmt.Printf("Reason: %v\n", r)
            fmt.Printf("Stack:\n%s\n", string(debug.Stack()))
        }
    }()
    fn()
}
