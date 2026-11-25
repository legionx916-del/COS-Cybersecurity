package providers

// Desktop and CLI assistants. ISI does not scrape these applications or reuse
// their sessions; the engine reports them as UNSUPPORTED unless the vendor
// publishes a local interface the operator can point a profile at.

func NewCursorProvider() Provider     { return newEngineProvider(Default(), "cursor") }
func NewGeminiProvider() Provider     { return newEngineProvider(Default(), "gemini") }
func NewCopilotProvider() Provider    { return newEngineProvider(Default(), "copilot") }
func NewKimiProvider() Provider       { return newEngineProvider(Default(), "kimi") }
func NewHermesProvider() Provider     { return newEngineProvider(Default(), "hermes") }
func NewClaudeCodeProvider() Provider { return newEngineProvider(Default(), "claude-code") }
func NewCodexProvider() Provider      { return newEngineProvider(Default(), "codex") }
func NewOpenCodeProvider() Provider   { return newEngineProvider(Default(), "opencode") }
