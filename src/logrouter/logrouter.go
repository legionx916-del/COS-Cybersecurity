package logrouter

import (
    "fmt"
    "time"
)

type Log struct {
    Plane    string
    Message  string
    EventID  string
    Time     string
}

func Route(l Log) {
    fmt.Printf("[%s] %s | %s | %s\n",
        l.Plane,
        l.Time,
        l.EventID,
        l.Message,
    )
}

func Emit(plane, eventID, msg string) {
    Route(Log{
        Plane:   plane,
        Message: msg,
        EventID: eventID,
        Time:    time.Now().UTC().Format(time.RFC3339),
    })
}
