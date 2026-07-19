package predictive

import (
    "strings"
    "sync"
)

type TokenCache struct {
    mu         sync.RWMutex
    Dictionary []string
}

var Instance = &TokenCache{
    Dictionary: []string{
        "deployment", "configuration", "cryptographic", "quantum", 
        "security", "infrastructure", "operational", "optimization",
    },
}

// GetPredictions scans the matrix for terms matching the user's active keyboard stream fragment
func GetPredictions(fragment string) []string {
    Instance.mu.RLock()
    defer Instance.mu.RUnlock()

    if len(fragment) < 2 {
        return nil
    }

    lowered := strings.ToLower(fragment)
    var matches []string

    for _, word := range Instance.Dictionary {
        if strings.HasPrefix(word, lowered) {
            matches = append(matches, word)
            if len(matches) >= 3 { // Limit to top 3 predictions for speed
                break
            }
        }
    }
    return matches
}
