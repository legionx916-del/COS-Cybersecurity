package metrics

import (
    "sync"
)

type Metrics struct {
    mu      sync.Mutex
    Counters map[string]int
}

func New() *Metrics {
    return &Metrics{
        Counters: make(map[string]int),
    }
}

func (m *Metrics) Inc(key string) {
    m.mu.Lock()
    m.Counters[key]++
    m.mu.Unlock()
}

func (m *Metrics) Get(key string) int {
    m.mu.Lock()
    v := m.Counters[key]
    m.mu.Unlock()
    return v
}
