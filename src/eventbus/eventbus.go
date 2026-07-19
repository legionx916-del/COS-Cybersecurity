package eventbus

import (
    "fmt"
    "sync"

    "COS-Cybersecurity/src/handlers"
)

type Event struct {
    Type    string
    EventID string
}

type Bus struct {
    subscribers map[string][]chan Event
    mu          sync.RWMutex
}

func NewBus() *Bus {
    return &Bus{
        subscribers: make(map[string][]chan Event),
    }
}

func (b *Bus) Subscribe(eventType string) <-chan Event {
    ch := make(chan Event, 16)

    b.mu.Lock()
    b.subscribers[eventType] = append(b.subscribers[eventType], ch)
    b.mu.Unlock()

    return ch
}

func (b *Bus) Publish(ev Event) {
    b.mu.RLock()
    subs := b.subscribers[ev.Type]
    b.mu.RUnlock()

    for _, ch := range subs {
        select {
        case ch <- ev:
        default:
            fmt.Println("eventbus: subscriber channel full, dropping event", ev.EventID)
        }
    }

    if ev.Type == "quantum.pipeline.run" {
        go handlers.RunQuantumPipeline(ev.EventID)
    }
}
