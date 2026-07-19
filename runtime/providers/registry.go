package providers

func NewRegistry() []Provider {
	return []Provider{
		NewCrewAIProvider(),
		NewSwarmOnlineProvider(),
		NewAutoGenProvider(),
		NewSwarmLocalProvider(),
		NewCursorProvider(),
		NewGeminiProvider(),
		NewCopilotProvider(),
		NewKimiProvider(),
		NewHermesProvider(),
		NewClaudeCodeProvider(),
		NewCodexProvider(),
		NewOpenCodeProvider(),
	}
}
