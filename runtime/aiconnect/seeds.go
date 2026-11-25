package aiconnect

// DefaultProfiles is the connection catalogue. Every entry is either a real
// adapter with a documented protocol, or an explicit UNSUPPORTED declaration
// explaining why ISI will not claim a connection it does not have.
//
// The IDs also preserve the twelve provider names that existed before the
// connection engine (crewai-online, swarm-online, autogen-online, swarm-local,
// cursor, gemini, copilot, kimi, hermes, claude-code, codex, opencode), so saved
// references keep resolving — they now report real capability instead of echoing
// the prompt back as if a model had answered.
func DefaultProfiles() []Profile {
	textCaps := Capabilities{TextGeneration: true, Streaming: true, ToolCalling: true}
	localCaps := Capabilities{TextGeneration: true, Streaming: true, ToolCalling: true, ContextWindow: 8192}

	profiles := []Profile{
		{
			ID: "openai", Name: "OpenAI", Kind: KindAPIProvider, Provider: "OpenAI",
			Protocol: ProtocolOpenAIChat, Endpoint: "https://api.openai.com/v1", Model: "gpt-4o-mini",
			AuthMethods: []AuthMethod{AuthAPIKey}, RequiresCredentials: true,
			Capabilities: Capabilities{TextGeneration: true, Streaming: true, ToolCalling: true, Vision: true, Embeddings: true, ContextWindow: 128000, MaxOutput: 16384},
			Priority:     20,
			DocumentedLimits: []string{
				"Uses a key the operator supplies; ISI ships no provider credential.",
				"Usage is billed by the provider to the key owner.",
			},
		},
		{
			ID: "anthropic", Name: "Anthropic", Kind: KindAPIProvider, Provider: "Anthropic",
			Protocol: ProtocolAnthropic, Endpoint: "https://api.anthropic.com", Model: "claude-3-5-haiku-latest",
			AuthMethods: []AuthMethod{AuthAPIKey}, RequiresCredentials: true,
			Capabilities: Capabilities{TextGeneration: true, Streaming: true, ToolCalling: true, Vision: true, ContextWindow: 200000, MaxOutput: 8192},
			Priority:     21,
		},
		{
			ID: "gemini", Name: "Google Gemini", Kind: KindAPIProvider, Provider: "Google",
			Protocol: ProtocolGemini, Endpoint: "https://generativelanguage.googleapis.com", Model: "gemini-2.0-flash",
			AuthMethods: []AuthMethod{AuthAPIKey}, RequiresCredentials: true,
			Capabilities: Capabilities{TextGeneration: true, Streaming: true, ToolCalling: true, Vision: true, Embeddings: true, ContextWindow: 1048576},
			Priority:     22,
			DocumentedLimits: []string{
				"Key is sent in the x-goog-api-key header, never in a URL.",
			},
		},
		{
			ID: "openrouter", Name: "OpenRouter", Kind: KindAPIProvider, Provider: "OpenRouter",
			Protocol: ProtocolOpenAIChat, Endpoint: "https://openrouter.ai/api/v1", Model: "openai/gpt-4o-mini",
			AuthMethods: []AuthMethod{AuthAPIKey}, RequiresCredentials: true,
			Capabilities: Capabilities{TextGeneration: true, Streaming: true, ToolCalling: true, ContextWindow: 128000},
			Priority:     30,
		},
		{
			ID: "oauth-openai", Name: "OAuth-delegated OpenAI-compatible resource", Kind: KindOAuth, Provider: "OAuth2",
			Protocol:    ProtocolOAuthOpenAI,
			AuthMethods: []AuthMethod{AuthOAuth2}, RequiresCredentials: true,
			Capabilities: textCaps, Priority: 40,
			DocumentedLimits: []string{
				"refresh_token and client_credentials grants are implemented; interactive authorization-code/PKCE and device-code flows are not.",
				"Set the resource endpoint plus a token_endpoint credential, then connect.",
			},
		},
		{
			ID: "ollama", Name: "Ollama (local)", Kind: KindLocalRuntime, Provider: "Ollama",
			Protocol: ProtocolOllama, Endpoint: "http://127.0.0.1:11434", Model: "llama3.2",
			AuthMethods: []AuthMethod{AuthNone, AuthBearer}, RequiresCredentials: false,
			Capabilities: localCaps, Priority: 10,
			DocumentedLimits: []string{"Runs on the operator's own hardware; no cloud credential is required."},
		},
		{
			ID: "lmstudio", Name: "LM Studio (local)", Kind: KindLocalRuntime, Provider: "LM Studio",
			Protocol: ProtocolOpenAIChat, Endpoint: "http://127.0.0.1:1234/v1",
			AuthMethods: []AuthMethod{AuthNone, AuthAPIKey}, RequiresCredentials: false,
			Capabilities: localCaps, Priority: 11,
		},
		{
			ID: "llama-cpp", Name: "llama.cpp server (local/LAN)", Kind: KindSelfHosted, Provider: "llama.cpp",
			Protocol: ProtocolOpenAIChat, Endpoint: "http://127.0.0.1:8080/v1",
			AuthMethods: []AuthMethod{AuthNone, AuthAPIKey, AuthCustomHdr}, RequiresCredentials: false,
			Capabilities: localCaps, Priority: 12,
		},
		{
			ID: "enterprise-openai-compatible", Name: "Enterprise AI platform (OpenAI-compatible gateway)", Kind: KindEnterprisePlatform,
			Protocol:    ProtocolOpenAIChat,
			AuthMethods: []AuthMethod{AuthAPIKey, AuthBearer, AuthCustomHdr, AuthOAuth2}, RequiresCredentials: true,
			Capabilities: textCaps, Priority: 50,
			DocumentedLimits: []string{
				"Connects only to a gateway the operator names; no vendor-private interface is assumed.",
			},
		},
		{
			ID: "mcp", Name: "MCP server (streamable HTTP)", Kind: KindMCP, Provider: "MCP",
			Protocol:     ProtocolMCP,
			AuthMethods:  []AuthMethod{AuthNone, AuthBearer, AuthAPIKey, AuthCustomHdr},
			Capabilities: Capabilities{ToolCalling: true}, Priority: 60,
			DocumentedLimits: []string{
				"HTTP JSON-RPC transport only; stdio MCP servers are not spawned.",
				"MCP exposes tools, not text generation.",
			},
		},
		{
			ID: "a2a", Name: "A2A agent", Kind: KindA2A, Provider: "A2A",
			Protocol:     ProtocolA2A,
			AuthMethods:  []AuthMethod{AuthNone, AuthBearer, AuthAPIKey, AuthCustomHdr},
			Capabilities: textCaps, Priority: 61,
			DocumentedLimits: []string{"message/send only; message/stream is not implemented."},
		},
		{
			ID: "crewai-online", Name: "CrewAI agent service", Kind: KindAgentFramework, Provider: "CrewAI",
			Protocol:    ProtocolA2A,
			AuthMethods: []AuthMethod{AuthNone, AuthBearer, AuthAPIKey}, Capabilities: textCaps, Priority: 62,
			DocumentedLimits: []string{"Requires an A2A endpoint exposed by the CrewAI deployment."},
		},
		{
			ID: "swarm-online", Name: "Swarm coordinator", Kind: KindAgentFramework, Provider: "Swarm",
			Protocol:    ProtocolA2A,
			AuthMethods: []AuthMethod{AuthNone, AuthBearer, AuthAPIKey}, Capabilities: textCaps, Priority: 63,
			DocumentedLimits: []string{"Requires an A2A endpoint exposed by the swarm coordinator."},
		},
		{
			ID: "autogen-online", Name: "AutoGen agent service", Kind: KindAgentFramework, Provider: "AutoGen",
			Protocol:    ProtocolA2A,
			AuthMethods: []AuthMethod{AuthNone, AuthBearer, AuthAPIKey}, Capabilities: textCaps, Priority: 64,
			DocumentedLimits: []string{"Requires an A2A endpoint exposed by the AutoGen deployment."},
		},
		{
			ID: "swarm-local", Name: "Local agent swarm", Kind: KindLocalRuntime, Provider: "Swarm",
			Protocol:    ProtocolA2A,
			AuthMethods: []AuthMethod{AuthNone}, Capabilities: textCaps, Priority: 13,
			DocumentedLimits: []string{"Requires a loopback A2A endpoint."},
		},
		{
			ID: "browser-integration", Name: "Browser-based AI integration", Kind: KindBrowserIntegration,
			Protocol: ProtocolUnsupported, State: StateUnsupported,
			AuthMethods: []AuthMethod{}, Capabilities: Capabilities{},
			DocumentedLimits: []string{
				"Being signed in to a provider's web UI does not authorise programmatic inference. ISI performs no browser automation and reports this connection as unsupported rather than impersonating a session.",
			},
		},
		{
			ID: "webhook", Name: "Outbound webhook / SDK events", Kind: KindOutboundWebhook,
			Protocol: ProtocolUnsupported, State: StateUnsupported,
			AuthMethods: []AuthMethod{}, Capabilities: Capabilities{},
			DocumentedLimits: []string{"Outbound event delivery only; it cannot serve inference."},
		},
		nativeUnsupported("cursor", "Cursor"),
		nativeUnsupported("copilot", "GitHub Copilot"),
		nativeUnsupported("kimi", "Kimi"),
		nativeUnsupported("hermes", "Hermes"),
		nativeUnsupported("claude-code", "Claude Code"),
		nativeUnsupported("codex", "Codex"),
		nativeUnsupported("opencode", "OpenCode"),
	}
	return append(profiles, ecosystemProfiles()...)
}

// nativeUnsupported declares a desktop/CLI assistant that ISI will not claim to
// drive. If the vendor publishes a local interface, an operator can point a
// self-hosted or OpenAI-compatible profile at it instead.
func nativeUnsupported(id, name string) Profile {
	return Profile{
		ID: id, Name: name, Kind: KindNativeApp, Protocol: ProtocolUnsupported,
		State: StateUnsupported, AuthMethods: []AuthMethod{}, Capabilities: Capabilities{},
		DocumentedLimits: []string{
			"No documented programmatic inference interface is assumed for this application. ISI does not scrape its UI or reuse its session. Configure a self-hosted profile if the vendor publishes an endpoint.",
		},
	}
}
