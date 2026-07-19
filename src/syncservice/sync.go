package syncservice

import (
    "fmt"
    "sync"
)

type SyncService struct {
    mu    sync.Mutex
    flags map[string]bool
}

func New() *SyncService {
    return &SyncService{
        flags: make(map[string]bool),
    }
}

func (s *SyncService) Set(flag string, value bool) {
    s.mu.Lock()
    s.flags[flag] = value
    s.mu.Unlock()
}

func (s *SyncService) Get(flag string) bool {
    s.mu.Lock()
    v := s.flags[flag]
    s.mu.Unlock()
    return v
}

func (s *SyncService) Signal(flag string) {
    s.Set(flag, true)
    fmt.Printf("SyncService: signal raised for %s\n", flag)
}
