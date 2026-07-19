package providers

import "fmt"

type crewAIProvider struct{}
type swarmOnlineProvider struct{}
type autoGenProvider struct{}

func NewCrewAIProvider() Provider      { return &crewAIProvider{} }
func NewSwarmOnlineProvider() Provider { return &swarmOnlineProvider{} }
func NewAutoGenProvider() Provider     { return &autoGenProvider{} }

func (p *crewAIProvider) Name() string      { return "crewai-online" }
func (p *swarmOnlineProvider) Name() string { return "swarm-online" }
func (p *autoGenProvider) Name() string     { return "autogen-online" }

func (p *crewAIProvider) Execute(prompt string) (string, error) {
	return fmt.Sprintf("[CrewAI] %s", prompt), nil
}

func (p *swarmOnlineProvider) Execute(prompt string) (string, error) {
	return fmt.Sprintf("[SwarmOnline] %s", prompt), nil
}

func (p *autoGenProvider) Execute(prompt string) (string, error) {
	return fmt.Sprintf("[AutoGen] %s", prompt), nil
}
