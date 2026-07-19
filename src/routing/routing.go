package routing

import (
    "sync"
)

type RouteTable struct {
    mu     sync.RWMutex
    routes map[string]string
}

func New() *RouteTable {
    return &RouteTable{
        routes: make(map[string]string),
    }
}

func (rt *RouteTable) Add(eventType, target string) {
    rt.mu.Lock()
    rt.routes[eventType] = target
    rt.mu.Unlock()
}

func (rt *RouteTable) Resolve(eventType string) string {
    rt.mu.RLock()
    t := rt.routes[eventType]
    rt.mu.RUnlock()
    return t
}
