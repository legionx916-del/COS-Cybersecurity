package qstatecache

import "fmt"

func Cache(eventID string, state string) {
    fmt.Printf("QStateCache: %s -> %s\n", eventID, state)
}
