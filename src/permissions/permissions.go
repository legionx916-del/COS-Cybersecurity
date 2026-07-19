package permissions

import (
    "fmt"
)

type PermissionSet struct {
    Allowed map[string]bool
}

func New() *PermissionSet {
    return &PermissionSet{
        Allowed: make(map[string]bool),
    }
}

func (p *PermissionSet) Grant(action string) {
    p.Allowed[action] = true
}

func (p *PermissionSet) Revoke(action string) {
    p.Allowed[action] = false
}

func (p *PermissionSet) Check(action string) bool {
    allowed := p.Allowed[action]
    if !allowed {
        fmt.Printf("Permission denied for action: %s\n", action)
    }
    return allowed
}
