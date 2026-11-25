package aiconnect

import (
	"fmt"
	"net/http"
	"sort"
	"sync"
)

// AdapterFactory builds an adapter bound to one HTTP client.
type AdapterFactory func(client *http.Client) Adapter

var (
	registryMu sync.RWMutex
	registry   = map[string]AdapterFactory{}
)

// RegisterAdapter adds a connection protocol. This is the extension point: a new
// provider needs an Adapter implementation, an init() call here (or an explicit
// registration at startup), and a Profile in the catalogue. The engine core,
// routing, state machine, credential handling and API are not touched.
//
// Registering the same protocol twice returns an error instead of silently
// replacing an existing adapter.
func RegisterAdapter(protocol string, factory AdapterFactory) error {
	if protocol == "" || factory == nil {
		return fmt.Errorf("%w: protocol and factory are required", ErrInvalidRequest)
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, exists := registry[protocol]; exists {
		return fmt.Errorf("%w: adapter %q is already registered", ErrInvalidRequest, protocol)
	}
	registry[protocol] = factory
	return nil
}

// RegisteredProtocols lists every adapter the engine can select.
func RegisteredProtocols() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make([]string, 0, len(registry))
	for protocol := range registry {
		out = append(out, protocol)
	}
	sort.Strings(out)
	return out
}

func lookupAdapter(protocol string, client *http.Client) (Adapter, bool) {
	registryMu.RLock()
	factory, ok := registry[protocol]
	registryMu.RUnlock()
	if !ok {
		return nil, false
	}
	return factory(client), true
}

func mustRegister(protocol string, factory AdapterFactory) {
	if err := RegisterAdapter(protocol, factory); err != nil {
		panic(err)
	}
}

// The built-in catalogue. Adding a provider by protocol alone (OpenAI-compatible
// vendors, gateways, self-hosted runtimes) needs no new code here: it is a
// profile with an endpoint.
func init() {
	mustRegister(ProtocolOpenAIChat, func(client *http.Client) Adapter {
		return &openAIAdapter{wire: wire{client: client}}
	})
	mustRegister(ProtocolAnthropic, func(client *http.Client) Adapter {
		return &anthropicAdapter{wire: wire{client: client}}
	})
	mustRegister(ProtocolGemini, func(client *http.Client) Adapter {
		return &geminiAdapter{wire: wire{client: client}}
	})
	mustRegister(ProtocolOllama, func(client *http.Client) Adapter {
		return &ollamaAdapter{wire: wire{client: client}}
	})
	mustRegister(ProtocolMCP, func(client *http.Client) Adapter {
		return &mcpAdapter{wire: wire{client: client}}
	})
	mustRegister(ProtocolA2A, func(client *http.Client) Adapter {
		return &a2aAdapter{wire: wire{client: client}}
	})
	mustRegister(ProtocolOAuthOpenAI, func(client *http.Client) Adapter {
		w := wire{client: client}
		return &oauthOpenAIAdapter{wire: w, resource: &openAIAdapter{wire: w}}
	})
	mustRegister(ProtocolAzureOpenAI, func(client *http.Client) Adapter {
		return &azureAdapter{wire: wire{client: client}}
	})
	mustRegister(ProtocolBedrock, func(client *http.Client) Adapter {
		return &bedrockAdapter{wire: wire{client: client}}
	})
}
