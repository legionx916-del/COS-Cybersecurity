package providers

type Provider interface {
	Name() string
	Execute(prompt string) (string, error)
}
