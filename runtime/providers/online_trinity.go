package providers

// Agent frameworks reachable through an A2A endpoint. Without one they report
// UNSUPPORTED rather than pretending a coordinator answered.

func NewCrewAIProvider() Provider      { return newEngineProvider(Default(), "crewai-online") }
func NewSwarmOnlineProvider() Provider { return newEngineProvider(Default(), "swarm-online") }
func NewAutoGenProvider() Provider     { return newEngineProvider(Default(), "autogen-online") }
