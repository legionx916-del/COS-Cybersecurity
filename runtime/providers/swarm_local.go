package providers

import "fmt"

type swarmLocalProvider struct{}

func NewSwarmLocalProvider() Provider { return &swarmLocalProvider{} }

func (p *swarmLocalProvider) Name() string { return "swarm-local" }

func (p *swarmLocalProvider) Execute(prompt string) (string, error) {
	return fmt.Sprintf("[SwarmLocal] %s", prompt), nil
}
