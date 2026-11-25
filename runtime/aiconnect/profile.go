// Package aiconnect implements the ISI Universal AI Connection Engine.
//
// The engine treats a connection to an AI as a *verified capability*, not as a
// configuration row. A profile can therefore only reach CONNECTED after a real
// request succeeded against the endpoint, and only reach VERIFIED after its
// advertised capabilities were exercised. Anything else is reported as one of
// the explicit failure states below — never as success.
package aiconnect

import "time"

// State is the lifecycle position of a connection profile.
type State string

const (
	StateDiscovered       State = "DISCOVERED"
	StateAuthRequired     State = "AUTH_REQUIRED"
	StateAuthenticating   State = "AUTHENTICATING"
	StateConnected        State = "CONNECTED"
	StateVerified         State = "VERIFIED"
	StateUnavailable      State = "UNAVAILABLE"
	StateUnsupported      State = "UNSUPPORTED"
	StateAuthFailed       State = "AUTH_FAILED"
	StatePermissionDenied State = "PERMISSION_DENIED"
	StateDegraded         State = "DEGRADED"
)

// stateTransitions is the only permitted set of state changes. It exists so a
// bug in an adapter cannot promote a profile past a connection that never
// happened.
var stateTransitions = map[State][]State{
	StateDiscovered:       {StateAuthRequired, StateAuthenticating, StateUnavailable, StateUnsupported, StateDegraded},
	StateAuthRequired:     {StateAuthenticating, StateAuthFailed, StatePermissionDenied, StateUnavailable, StateUnsupported, StateDiscovered},
	StateAuthenticating:   {StateConnected, StateAuthFailed, StatePermissionDenied, StateUnavailable, StateDegraded},
	StateConnected:        {StateVerified, StateDegraded, StateUnavailable, StateAuthFailed, StatePermissionDenied, StateAuthRequired, StateConnected},
	StateVerified:         {StateVerified, StateDegraded, StateUnavailable, StateAuthFailed, StatePermissionDenied, StateAuthRequired},
	StateDegraded:         {StateConnected, StateVerified, StateDegraded, StateUnavailable, StateAuthFailed, StatePermissionDenied, StateAuthRequired, StateDiscovered},
	StateUnavailable:      {StateDiscovered, StateAuthRequired, StateAuthenticating, StateUnavailable, StateUnsupported},
	StateAuthFailed:       {StateAuthRequired, StateAuthenticating, StateAuthFailed, StateUnavailable, StateDiscovered},
	StatePermissionDenied: {StateAuthRequired, StateAuthenticating, StatePermissionDenied, StateUnavailable, StateDiscovered},
	StateUnsupported:      {StateUnsupported, StateDiscovered, StateAuthRequired, StateUnavailable},
}

// CanTransition reports whether from -> to is a legal lifecycle step.
func CanTransition(from, to State) bool {
	if from == to {
		return true
	}
	for _, allowed := range stateTransitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}

// Kind is the class of connection, which determines what "connecting" means.
type Kind string

const (
	KindAPIProvider        Kind = "api_provider"
	KindOAuth              Kind = "oauth"
	KindMCP                Kind = "mcp"
	KindA2A                Kind = "a2a"
	KindLocalRuntime       Kind = "local_runtime"
	KindSelfHosted         Kind = "self_hosted"
	KindAgentFramework     Kind = "agent_framework"
	KindNativeApp          Kind = "native_app"
	KindBrowserIntegration Kind = "browser_integration"
	KindEnterprisePlatform Kind = "enterprise_platform"
	KindOutboundWebhook    Kind = "outbound_webhook"
)

// AuthMethod is a credential mechanism a profile can actually use.
type AuthMethod string

const (
	AuthNone       AuthMethod = "none"
	AuthAPIKey     AuthMethod = "api_key"
	AuthBearer     AuthMethod = "bearer_token"
	AuthOAuth2     AuthMethod = "oauth2"
	AuthCustomHdr  AuthMethod = "custom_header"
	AuthAWSSigV4   AuthMethod = "aws_sigv4"
	AuthDeviceCode AuthMethod = "device_code"
)

// Credential field names accepted by the adapters.
const (
	FieldAPIKey       = "api_key"
	FieldToken        = "token"
	FieldAccessToken  = "access_token"
	FieldRefreshToken = "refresh_token"
	FieldClientID     = "client_id"
	FieldClientSecret = "client_secret"
	FieldTokenURL     = "token_endpoint"
	FieldHeaderName   = "header_name"
	FieldHeaderValue  = "header_value"
	FieldScope        = "scope"
	FieldAccessKey    = "access_key"
	FieldSecretKey    = "secret_key"
	FieldSessionToken = "session_token"
)

// Capabilities describes what a profile claims and, through Verification, what
// has actually been exercised.
type Capabilities struct {
	TextGeneration bool `json:"text_generation"`
	Streaming      bool `json:"streaming"`
	ToolCalling    bool `json:"tool_calling"`
	Embeddings     bool `json:"embeddings"`
	Vision         bool `json:"vision"`
	ContextWindow  int  `json:"context_window,omitempty"`
	MaxOutput      int  `json:"max_output_tokens,omitempty"`
}

// CredentialStatus is the safe, non-secret description of stored credentials.
type CredentialStatus struct {
	Configured  bool       `json:"configured"`
	Fields      []string   `json:"fields,omitempty"`
	Fingerprint string     `json:"fingerprint,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

// Verification records which capabilities were proven, when, and how fast.
type Verification struct {
	Tested        []string  `json:"tested"`
	Failed        []string  `json:"failed,omitempty"`
	LatencyMS     int64     `json:"latency_ms"`
	Model         string    `json:"model,omitempty"`
	Sample        string    `json:"sample,omitempty"`
	StreamingOK   bool      `json:"streaming_verified"`
	ToolsOK       bool      `json:"tools_verified"`
	ContextWindow int       `json:"context_window,omitempty"`
	At            time.Time `json:"at"`
}

// AgentCard is the A2A discovery document, reduced to what ISI routes on.
type AgentCard struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	URL         string   `json:"url,omitempty"`
	Version     string   `json:"version,omitempty"`
	Skills      []string `json:"skills,omitempty"`
	Streaming   bool     `json:"streaming"`
}

// Profile is one connection target and its negotiated state.
type Profile struct {
	ID                  string           `json:"id"`
	Name                string           `json:"name"`
	Kind                Kind             `json:"kind"`
	Provider            string           `json:"provider,omitempty"`
	Protocol            string           `json:"protocol"`
	Endpoint            string           `json:"endpoint,omitempty"`
	Model               string           `json:"model,omitempty"`
	APIVersion          string           `json:"api_version,omitempty"`
	Region              string           `json:"region,omitempty"`
	Transport           string           `json:"transport"`
	AuthMethods         []AuthMethod     `json:"auth_methods"`
	RequiresCredentials bool             `json:"requires_credentials"`
	Scopes              []string         `json:"scopes,omitempty"`
	Capabilities        Capabilities     `json:"capabilities"`
	State               State            `json:"state"`
	StateReason         string           `json:"state_reason,omitempty"`
	LastError           string           `json:"last_error,omitempty"`
	LastCheckedAt       *time.Time       `json:"last_checked_at,omitempty"`
	LastVerifiedAt      *time.Time       `json:"last_verified_at,omitempty"`
	Verification        *Verification    `json:"verification,omitempty"`
	Credential          CredentialStatus `json:"credential"`
	ConsecutiveFailures int              `json:"consecutive_failures,omitempty"`
	DocumentedLimits    []string         `json:"documented_limitations,omitempty"`
	Models              []string         `json:"models,omitempty"`
	Tools               []string         `json:"tools,omitempty"`
	AgentCard           *AgentCard       `json:"agent_card,omitempty"`
	Priority            int              `json:"priority"`
}

// SupportsMethod reports whether the profile can use the given auth method.
func (p Profile) SupportsMethod(m AuthMethod) bool {
	for _, have := range p.AuthMethods {
		if have == m {
			return true
		}
	}
	return false
}

// Tool is a function the model may call.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Schema      map[string]any `json:"schema,omitempty"`
}

// ToolCall is a model-requested invocation.
type ToolCall struct {
	ID        string         `json:"id,omitempty"`
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

// Usage reports token accounting where the provider supplies it.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens,omitempty"`
	CompletionTokens int `json:"completion_tokens,omitempty"`
}

// Requirements narrows routing to profiles that can actually serve a request.
type Requirements struct {
	Model          string `json:"model,omitempty"`
	Streaming      bool   `json:"streaming,omitempty"`
	ToolCalling    bool   `json:"tool_calling,omitempty"`
	MinContextSize int    `json:"min_context,omitempty"`
	ProfileID      string `json:"profile,omitempty"`
}

// ResponseFormat asks for structured output. Providers that cannot honour it
// return ErrUnsupported instead of pretending the output is constrained.
type ResponseFormat struct {
	Type   string         `json:"type"`
	Name   string         `json:"name,omitempty"`
	Schema map[string]any `json:"schema,omitempty"`
	Strict bool           `json:"strict,omitempty"`
}

// Image is an inline (base64) or remote image for multimodal requests.
type Image struct {
	URL       string `json:"url,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
}

// Request is a provider-neutral inference request.
type Request struct {
	Prompt         string          `json:"prompt"`
	System         string          `json:"system,omitempty"`
	Model          string          `json:"model,omitempty"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	Tools          []Tool          `json:"tools,omitempty"`
	ToolChoice     string          `json:"tool_choice,omitempty"`
	Images         []Image         `json:"images,omitempty"`
	ResponseFormat *ResponseFormat `json:"response_format,omitempty"`
	Profile        string          `json:"profile,omitempty"`
	Requirements   Requirements    `json:"requirements,omitempty"`
}

// Response is a provider-neutral completion.
type Response struct {
	Text      string     `json:"text"`
	Model     string     `json:"model,omitempty"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	Usage     Usage      `json:"usage,omitempty"`
	LatencyMS int64      `json:"latency_ms"`
	Streamed  bool       `json:"streamed"`
}

// Delta is one streaming chunk.
type Delta struct {
	Text string `json:"text"`
}

// Result is an executed request plus the connection that served it.
type Result struct {
	ProfileID    string        `json:"profile_id"`
	State        State         `json:"state"`
	Response     *Response     `json:"response"`
	Verification *Verification `json:"verification,omitempty"`
}

// Discovery is what an endpoint advertises about itself.
type Discovery struct {
	Models       []string
	Tools        []string
	AgentCard    *AgentCard
	Capabilities *Capabilities
}

// HealthReport summarises the whole capability network.
type HealthReport struct {
	Ready     int           `json:"ready"`
	Total     int           `json:"total"`
	ByState   map[State]int `json:"by_state"`
	Profiles  []Profile     `json:"profiles"`
	CheckedAt time.Time     `json:"checked_at"`
}
