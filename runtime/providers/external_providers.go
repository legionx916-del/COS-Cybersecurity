package providers

import "fmt"

type cursorProvider struct{}
type geminiProvider struct{}
type copilotProvider struct{}
type kimiProvider struct{}
type hermesProvider struct{}
type claudeCodeProvider struct{}
type codexProvider struct{}
type openCodeProvider struct{}

func NewCursorProvider() Provider     { return &cursorProvider{} }
func NewGeminiProvider() Provider     { return &geminiProvider{} }
func NewCopilotProvider() Provider    { return &copilotProvider{} }
func NewKimiProvider() Provider       { return &kimiProvider{} }
func NewHermesProvider() Provider     { return &hermesProvider{} }
func NewClaudeCodeProvider() Provider { return &claudeCodeProvider{} }
func NewCodexProvider() Provider      { return &codexProvider{} }
func NewOpenCodeProvider() Provider   { return &openCodeProvider{} }

func (p *cursorProvider) Name() string     { return "cursor" }
func (p *geminiProvider) Name() string     { return "gemini" }
func (p *copilotProvider) Name() string    { return "copilot" }
func (p *kimiProvider) Name() string       { return "kimi" }
func (p *hermesProvider) Name() string     { return "hermes" }
func (p *claudeCodeProvider) Name() string { return "claude-code" }
func (p *codexProvider) Name() string      { return "codex" }
func (p *openCodeProvider) Name() string   { return "opencode" }

func (p *cursorProvider) Execute(prompt string) (string, error) {
	return fmt.Sprintf("[Cursor] %s", prompt), nil
}

func (p *geminiProvider) Execute(prompt string) (string, error) {
	return fmt.Sprintf("[Gemini] %s", prompt), nil
}

func (p *copilotProvider) Execute(prompt string) (string, error) {
	return fmt.Sprintf("[Copilot] %s", prompt), nil
}

func (p *kimiProvider) Execute(prompt string) (string, error) {
	return fmt.Sprintf("[Kimi] %s", prompt), nil
}

func (p *hermesProvider) Execute(prompt string) (string, error) {
	return fmt.Sprintf("[Hermes] %s", prompt), nil
}

func (p *claudeCodeProvider) Execute(prompt string) (string, error) {
	return fmt.Sprintf("[ClaudeCode] %s", prompt), nil
}

func (p *codexProvider) Execute(prompt string) (string, error) {
	return fmt.Sprintf("[Codex] %s", prompt), nil
}

func (p *openCodeProvider) Execute(prompt string) (string, error) {
	return fmt.Sprintf("[OpenCode] %s", prompt), nil
}
