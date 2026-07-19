package config

import (
    "sync"
)

type Config struct {
    mu   sync.RWMutex
    data map[string]string
}

func New() *Config {
    return &Config{
        data: make(map[string]string),
    }
}

func (c *Config) Set(key, value string) {
    c.mu.Lock()
    c.data[key] = value
    c.mu.Unlock()
}

func (c *Config) Get(key string) string {
    c.mu.RLock()
    v := c.data[key]
    c.mu.RUnlock()
    return v
}
