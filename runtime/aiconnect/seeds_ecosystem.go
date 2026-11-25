package aiconnect

// ecosystemProfiles is the expansion set: commercial vendors, enterprise
// gateways, agent frameworks and more local runtimes. Vendors whose service is
// only reachable through an OpenAI-compatible API need no new adapter — they are
// profiles with an endpoint. Products with no public programmatic interface are
// declared UNSUPPORTED with the reason, so the catalogue never overstates reach.
func ecosystemProfiles() []Profile {
	apiKeyOnly := []AuthMethod{AuthAPIKey}
	openAICompat := Capabilities{TextGeneration: true, Streaming: true, ToolCalling: true}

	return []Profile{
		{
			ID: "azure-openai", Name: "Azure OpenAI", Kind: KindEnterprisePlatform, Provider: "Microsoft Azure",
			Protocol: ProtocolAzureOpenAI,
			Model:    "your-deployment-name", APIVersion: defaultAzureAPIVersion,
			AuthMethods: []AuthMethod{AuthAPIKey, AuthOAuth2}, RequiresCredentials: true,
			Capabilities: Capabilities{TextGeneration: true, Streaming: true, ToolCalling: true, Vision: true, ContextWindow: 128000},
			Priority:     23,
			DocumentedLimits: []string{
				"Set the resource endpoint (https://<resource>.openai.azure.com) and put the deployment name in the model field.",
				"Connection proof is a one-token completion: Azure exposes no data-plane model list.",
			},
		},
		{
			ID: "xai", Name: "xAI Grok", Kind: KindAPIProvider, Provider: "xAI",
			Protocol: ProtocolOpenAIChat, Endpoint: "https://api.x.ai/v1", Model: "grok-2-latest",
			AuthMethods: apiKeyOnly, RequiresCredentials: true,
			Capabilities: openAICompat, Priority: 24,
		},
		{
			ID: "deepseek", Name: "DeepSeek", Kind: KindAPIProvider, Provider: "DeepSeek",
			Protocol: ProtocolOpenAIChat, Endpoint: "https://api.deepseek.com/v1", Model: "deepseek-chat",
			AuthMethods: apiKeyOnly, RequiresCredentials: true,
			Capabilities: openAICompat, Priority: 25,
		},
		{
			ID: "mistral", Name: "Mistral AI", Kind: KindAPIProvider, Provider: "Mistral",
			Protocol: ProtocolOpenAIChat, Endpoint: "https://api.mistral.ai/v1", Model: "mistral-large-latest",
			AuthMethods: apiKeyOnly, RequiresCredentials: true,
			Capabilities: openAICompat, Priority: 26,
		},
		{
			ID: "perplexity", Name: "Perplexity", Kind: KindAPIProvider, Provider: "Perplexity",
			Protocol: ProtocolOpenAIChat, Endpoint: "https://api.perplexity.ai", Model: "sonar",
			AuthMethods: apiKeyOnly, RequiresCredentials: true,
			Capabilities: Capabilities{TextGeneration: true, Streaming: true, ContextWindow: 127072},
			Priority:     27,
		},
		{
			ID: "meta-llama", Name: "Meta Llama API", Kind: KindAPIProvider, Provider: "Meta",
			Protocol: ProtocolOpenAIChat, Endpoint: "https://api.llama.com/compat/v1", Model: "Llama-3.3-70B-Instruct",
			AuthMethods: apiKeyOnly, RequiresCredentials: true,
			Capabilities: openAICompat, Priority: 28,
			DocumentedLimits: []string{"Uses Meta's OpenAI-compatible endpoint where the account has access; Meta AI in consumer apps has no such interface."},
		},
		{
			ID: "huggingface", Name: "Hugging Face (router)", Kind: KindAPIProvider, Provider: "Hugging Face",
			Protocol: ProtocolOpenAIChat, Endpoint: "https://router.huggingface.co/v1", Model: "meta-llama/Llama-3.3-70B-Instruct",
			AuthMethods: apiKeyOnly, RequiresCredentials: true,
			Capabilities: openAICompat, Priority: 29,
			DocumentedLimits: []string{"Routes through the Hugging Face inference router; model availability depends on the account's providers."},
		},
		{
			ID: "aws-bedrock", Name: "AWS Bedrock", Kind: KindEnterprisePlatform, Provider: "AWS",
			Protocol: ProtocolBedrock, Region: "us-east-1",
			Endpoint:    "https://bedrock-runtime.us-east-1.amazonaws.com",
			Model:       "anthropic.claude-3-5-haiku-20241022-v1:0",
			AuthMethods: []AuthMethod{AuthAWSSigV4}, RequiresCredentials: true,
			Capabilities: Capabilities{TextGeneration: true, ContextWindow: 200000},
			Priority:     31,
			DocumentedLimits: []string{
				"Credentials: access_key + secret_key (+ session_token) supplied by the operator; no ambient AWS provider chain.",
				"InvokeModel only; streaming and Converse are not implemented.",
				"Request bodies are built for Anthropic-on-Bedrock or prompt-style models.",
			},
		},
		{
			ID: "vllm", Name: "vLLM (local/LAN)", Kind: KindSelfHosted, Provider: "vLLM",
			Protocol: ProtocolOpenAIChat, Endpoint: "http://127.0.0.1:8000/v1",
			AuthMethods: []AuthMethod{AuthNone, AuthAPIKey, AuthCustomHdr}, RequiresCredentials: false,
			Capabilities: Capabilities{TextGeneration: true, Streaming: true, ToolCalling: true, ContextWindow: 32768},
			Priority:     14,
		},
		{
			ID: "text-generation-webui", Name: "text-generation-webui", Kind: KindSelfHosted, Provider: "oobabooga",
			Protocol: ProtocolOpenAIChat, Endpoint: "http://127.0.0.1:5000/v1",
			AuthMethods: []AuthMethod{AuthNone, AuthAPIKey, AuthCustomHdr}, RequiresCredentials: false,
			Capabilities: Capabilities{TextGeneration: true, Streaming: true, ContextWindow: 8192},
			Priority:     15,
		},
		{
			ID: "mcp-enterprise", Name: "MCP server (authenticated)", Kind: KindMCP, Provider: "MCP",
			Protocol:    ProtocolMCP,
			AuthMethods: []AuthMethod{AuthBearer, AuthAPIKey, AuthCustomHdr}, RequiresCredentials: true,
			Capabilities: Capabilities{ToolCalling: true}, Priority: 65,
			DocumentedLimits: []string{"HTTP JSON-RPC transport; stdio servers are not spawned."},
		},
		{
			ID: "langgraph", Name: "LangGraph agent", Kind: KindAgentFramework, Provider: "LangGraph",
			Protocol:    ProtocolA2A,
			AuthMethods: []AuthMethod{AuthNone, AuthBearer, AuthAPIKey}, RequiresCredentials: false,
			Capabilities: openAICompat, Priority: 66,
			DocumentedLimits: []string{"Requires an A2A endpoint exposed by the LangGraph deployment."},
		},
		{
			ID: "openai-swarm", Name: "OpenAI Swarm agent", Kind: KindAgentFramework, Provider: "Swarm",
			Protocol:    ProtocolA2A,
			AuthMethods: []AuthMethod{AuthNone, AuthBearer, AuthAPIKey}, RequiresCredentials: false,
			Capabilities: openAICompat, Priority: 67,
			DocumentedLimits: []string{"A local Swarm script has no server interface; expose it over A2A to connect."},
		},
		{
			ID: "vertex-gemini", Name: "Google Vertex AI (Gemini)", Kind: KindEnterprisePlatform, Provider: "Google Cloud",
			Protocol: ProtocolUnsupported, State: StateUnsupported,
			AuthMethods: []AuthMethod{AuthOAuth2}, RequiresCredentials: true, Capabilities: Capabilities{},
			DocumentedLimits: []string{
				"Vertex needs service-account OAuth plus a project/location path; this adapter is not implemented.",
				"Use the Gemini API profile, or point an OAuth2 profile at a gateway that accepts bearer tokens.",
			},
		},
		{
			ID: "chatgpt", Name: "ChatGPT (consumer product)", Kind: KindNativeApp, Provider: "OpenAI",
			Protocol: ProtocolUnsupported, State: StateUnsupported,
			AuthMethods: []AuthMethod{}, Capabilities: Capabilities{},
			DocumentedLimits: []string{
				"A ChatGPT subscription does not grant programmatic inference. Use the OpenAI API profile with your own key.",
			},
		},
	}
}
