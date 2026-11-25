package providers

// The local swarm is reachable over a loopback A2A endpoint when one is
// configured; it has no implicit local inference interface.

func NewSwarmLocalProvider() Provider { return newEngineProvider(Default(), "swarm-local") }
