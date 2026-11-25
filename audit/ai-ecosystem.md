# ISI Universal AI Ecosystem — expansion record

Base: `f30d92f` (pre-rewrite), rewritten tip `9a55ff0`, branch
`freebuff/6ea46b795a354e6baa8f9cb1`. This phase expands the connection engine
without replacing it: the state machine, encrypted store, routing, connector API
and every legacy profile id are unchanged.

## 1. What changed

| Layer | Before | Now |
| --- | --- | --- |
| Adapter selection | switch inside `adapterFor` | global protocol registry (`RegisterAdapter`, `RegisteredProtocols`) |
| Protocols | 7 | 9 (`azure-openai`, `aws-bedrock` added) |
| Profiles | 24 | 39 (12 legacy ids preserved) |
| Discovery | manual endpoint configuration | `POST /v1/discover` probes local runtimes and adopts only answering endpoints |
| Routing | single best profile | `auto`, `chain`, `fanout` strategies (`POST /v1/orchestrate`) |
| Diagnostics | state reason only | `GET /v1/profiles/{id}/diagnostics` (config, DNS, TCP, TLS, recovery hint) |
| Structured output / images | prompt text only | per-adapter, documented, with explicit `ErrUnsupported` where absent |
| Failure handling | per-request failover | 3 consecutive failures demote a working profile to `DEGRADED` |

## 2. Adapter SDK

An adapter is one interface (`runtime/aiconnect/adapters.go`):

```go
type Adapter interface {
    Protocol() string
    Prepare(ctx, *Profile, *Credential) (*Credential, error)
    Probe(ctx, *Profile, *Credential) (*Discovery, error)
    Verify(ctx, *Profile, *Credential) (*Verification, error)
    Execute(ctx, *Profile, *Credential, Request) (*Response, error)
    Stream(ctx, *Profile, *Credential, Request, func(Delta) error) error
}
```

Registering is one call; the engine core, routing, state machine, encrypted
store and HTTP API are untouched:

```go
aiconnect.RegisterAdapter("acme-chat", func(client *http.Client) aiconnect.Adapter {
    return &acmeAdapter{client: client}
})
```

`RegisterAdapter` refuses duplicate protocols. `TestAdapterSDKRegistersNewProtocol`
registers a protocol that exists nowhere in the engine, connects it, executes it
and asserts the duplicate registration is rejected.

Most new providers need **no code at all**: an OpenAI-compatible vendor is a
profile with `protocol: "openai-chat"` and an endpoint.

## 3. Provider coverage

State is what the profile reports with no credentials and no endpoint.

| Profile id | Surface | Protocol | Auth | State without config |
| --- | --- | --- | --- | --- |
| `openai` | OpenAI API | `openai-chat` | api_key / bearer | `AUTH_REQUIRED` |
| `anthropic` | Claude API | `anthropic-messages` | x-api-key | `AUTH_REQUIRED` |
| `gemini` | Google Generative Language | `gemini-generatecontent` | x-goog-api-key | `AUTH_REQUIRED` |
| `openrouter` | OpenRouter | `openai-chat` | api_key | `AUTH_REQUIRED` |
| `xai` | xAI Grok | `openai-chat` | api_key | `AUTH_REQUIRED` |
| `deepseek` | DeepSeek | `openai-chat` | api_key | `AUTH_REQUIRED` |
| `mistral` | Mistral | `openai-chat` | api_key | `AUTH_REQUIRED` |
| `perplexity` | Perplexity | `openai-chat` | api_key | `AUTH_REQUIRED` |
| `meta-llama` | Meta Llama API | `openai-chat` | api_key | `AUTH_REQUIRED` |
| `huggingface` | HF inference router | `openai-chat` | api_key | `AUTH_REQUIRED` |
| `azure-openai` | Azure OpenAI deployment | `azure-openai` | api-key / Entra bearer | `AUTH_REQUIRED` |
| `aws-bedrock` | Bedrock Runtime | `aws-bedrock` | SigV4 access+secret(+session) | `AUTH_REQUIRED` |
| `enterprise-openai-compatible` | Enterprise gateway | `openai-chat` | api_key / header | `UNAVAILABLE` |
| `ollama` | Ollama | `ollama-chat` | none | `UNAVAILABLE` |
| `lmstudio`, `llama-cpp`, `vllm`, `text-generation-webui` | local / self-hosted | `openai-chat` | none / api_key / header | `UNAVAILABLE` |
| `mcp`, `mcp-enterprise` | MCP HTTP JSON-RPC | `mcp-jsonrpc` | none / bearer / api_key / header | `UNAVAILABLE` |
| `a2a`, `crewai-online`, `swarm-online`, `autogen-online`, `swarm-local`, `langgraph`, `openai-swarm` | A2A agents and frameworks | `a2a-jsonrpc` | none / bearer / api_key | `UNAVAILABLE` |
| `openai-oauth` | OAuth-delegated OpenAI-compatible resource | `openai-chat+oauth2` | refresh token / client credentials | `AUTH_REQUIRED` |
| `vertex-gemini` | Vertex AI | — | service-account OAuth | `UNSUPPORTED` (adapter not implemented) |
| `chatgpt` | ChatGPT consumer product | — | — | `UNSUPPORTED` (subscription ≠ API) |
| `copilot`, `cursor`, `kimi`, `hermes`, `claude-code`, `codex`, `opencode` | native apps / CLI sessions | — | — | `UNSUPPORTED` |
| `browser-integration`, `webhook` | browser session / outbound only | — | — | `UNSUPPORTED` |

Unsupported rows are declared, not approximated: connect and credential calls
return `ErrUnsupported` with the reason, and diagnostics repeats it.

## 4. The five capabilities

### 4.1 Automatic discovery

`Engine.Discover` probes candidates concurrently with a 3 s timeout:
Ollama `:11434`, LM Studio `:1234`, llama.cpp `:8080`, vLLM `:8000`,
text-generation-webui `:5000`. A candidate is `available` only when its own
protocol answered; a response yields models. Adoption fills an empty endpoint and
stops at `DISCOVERED` — discovery is never reported as a connection.

### 4.2 Connection negotiation

Per protocol:

- `openai-chat`: `GET /models` with api_key / bearer / custom header.
- `azure-openai`: `api-key` header (or Entra bearer) + `/openai/deployments/{deployment}/chat/completions?api-version=`; Azure exposes no data-plane model list, so the probe is a real one-token completion.
- `aws-bedrock`: `POST /model/{id}/invoke` signed with SigV4 (region from `region` or the endpoint host).
- `anthropic-messages`, `gemini-generatecontent`, `ollama-chat`, `mcp-jsonrpc`, `a2a-jsonrpc`, `openai-chat+oauth2`: unchanged and re-verified.

### 4.3 Capability intelligence

Capabilities are per profile (text, streaming, tools, vision, context window,
multimodal) and verification exercises what it declares. When a declared
capability fails, it is removed from the profile and listed under `failed`, so
the report never claims more than was tested.

Structured output and images:

| Adapter | json_object | json_schema | Images |
| --- | --- | --- | --- |
| OpenAI / Azure | `response_format: json_object` | `response_format: json_schema` | `image_url` (data URL or remote) |
| Gemini | `responseMimeType` | `responseMimeType` + `responseSchema` (Gemini dialect) | `inline_data` / `file_data` |
| Ollama | `format: "json"` | `format` = schema | base64 only (URLs rejected) |
| Anthropic | `ErrUnsupported` | `ErrUnsupported` | base64 or URL source block |
| Bedrock / MCP / A2A | `ErrUnsupported` where the surface has no equivalent | | |

Anthropic's Messages API has no native JSON mode, so it returns `ErrUnsupported`
instead of pretending the output is schema-constrained.

### 4.4 Intelligent routing and orchestration

- `auto`: verified profiles first, then priority, latency and id; failover across
  candidates on transport errors.
- `chain`: same ordering, returns the first answer.
- `fanout`: up to `max_agents` (default 3) eligible profiles are called in
  parallel; every output is returned with its own error. `answer` is the
  highest-ranked **actual** answer — no synthesized consensus.

### 4.5 Continuous expansion

New OpenAI-compatible vendor → profile only. New protocol → adapter + one
`RegisterAdapter` call. Neither touches `engine.go`, routing or the API.

## 5. Health, recovery and diagnostics

- Three consecutive failures demote `CONNECTED`/`VERIFIED` to `DEGRADED`;
  the next success clears the counter.
- `Diagnose` checks endpoint presence, credential presence (fingerprint only),
  adapter registration, DNS, TCP and TLS (certificate verified against system
  roots). It sends no provider request and does not change state.
- Each state maps to a specific recovery hint (supply credential, grant scope,
  start the service, replace the rejected key, …).

## 6. Evidence

Automated (`go test ./runtime/aiconnect`, 24 tests):

| Test | Proves |
| --- | --- |
| `TestLegacyProviderIDsPreserved` | the twelve legacy ids and their protocols are intact |
| `TestBuiltInProtocolsRegistered` | all nine protocols resolve through the registry |
| `TestAdapterSDKRegistersNewProtocol` | a new protocol connects and executes with no core edit; duplicates rejected |
| `TestAzureOpenAIAdapterDeploymentContract` | deployment path, `api-version`, `api-key` header, connect → verify → execute |
| `TestBedrockSignsInvokeModel` | SigV4 scope (`/us-east-1/bedrock/aws4_request`), signed headers, 64-hex signature, Anthropic-on-Bedrock body, invoke path |
| `TestBedrockDeclaresUnsupportedFeatures` | streaming and structured output refuse with `ErrUnsupported` |
| `TestDiscoveryProbesAndNeverClaimsConnection` | answering runtime adopted, closed port unavailable, state stays `DISCOVERED` |
| `TestFanoutCollectsEveryAgent` | two agents asked in parallel, both answers returned; chain and invalid strategy handled |
| `TestDiagnosticsExplainFailureWithoutChangingState` | TCP failure detected, state unchanged, recovery hint present |
| `TestOpenAIStructuredOutputAndImages` | `json_schema` body and data-URL image part sent as documented |
| `TestAnthropicRefusesStructuredOutput` | no faked JSON mode |

Live, against the connector on `127.0.0.1:8610` (restarted from this build; 39
profiles restored):

| Check | Result |
| --- | --- |
| `GET /v1/protocols` | `a2a-jsonrpc, anthropic-messages, aws-bedrock, azure-openai, gemini-generatecontent, mcp-jsonrpc, ollama-chat, openai-chat, openai-chat+oauth2` |
| `POST /v1/discover` | 5 candidates probed, all `available:false` (no local runtime is running in this VM) — an honest negative, not an error |
| `GET /v1/profiles/openai/diagnostics` | `DISCOVERED`, endpoint/credential/adapter/dns/tcp all `pass` |
| `POST /v1/profiles/openai/connect` + `/verify` | `CONNECTED` → `VERIFIED`, tested `generate, streaming` against the local test double |
| `POST /v1/profiles/vllm/credentials` + `/verify` | `CONNECTED` → `VERIFIED` (second agent) |
| `POST /v1/orchestrate` `fanout` | `2` outputs (`vllm`, `openai`), both answered; `answer`/`profile_id` set |
| `POST /api/connect/orchestrate` (Next bridge) | same fan-out through the console route, `2` outputs |
| `GET /v1/profiles/copilot/diagnostics` | `UNSUPPORTED`, adapter fail, recovery names the missing interface |

Reproduce:

```bash
export PATH=/tmp/go/bin:$PATH GOPATH=/tmp/gopath GOFLAGS=-mod=mod
go test ./runtime/aiconnect
go vet ./... && go test ./...
npm run typecheck && npm run build
bash scripts/scan-secrets.sh
```

## 7. Honest limits

- **No live vendor account was used.** Every `VERIFIED` row points at the local
  OpenAI-compatible test double on `127.0.0.1:8799`, not at a commercial vendor.
  Verification of the real services is still an owner action: add a key, connect,
  verify, and the same evidence path applies.
- **SigV4 is verified structurally** (headers, scope, signature length). It has
  not been accepted by AWS, because no AWS account is available here.
- **Bedrock is InvokeModel only.** No Converse, no event-stream responses;
  request bodies are built for Anthropic-on-Bedrock or prompt-style models.
- **Vertex AI is declared unsupported.** It needs service-account OAuth plus a
  project/location resource path; a partial implementation would be a false claim.
- **Gemini `responseSchema` must be supplied in Gemini's schema dialect**, not
  JSON Schema; the adapter passes it through unchanged.
- **`Reconnect` only re-establishes profiles that were `CONNECTED`/`DEGRADED`
  before a restart.** Restored profiles start at `DISCOVERED` and need a connect;
  this is unchanged behaviour, not a regression.
- **Security:** see `preservation-and-security.md` §3. Rotated secrets live only
  in `.env` (0600, gitignored); the rewritten history and clean bundle contain
  zero matches for the revoked values; `origin/main` still serves the old commit
  until an owner force-push, because this workspace has no push credentials.

## 8. Checkpoint

Tag `ecosystem-v1` on branch `freebuff/6ea46b795a354e6baa8f9cb1`, on top of the
rewritten `9a55ff0` (which itself carries `post-repair-validated`).

`artifacts/release/` was rebuilt from this tree:

| File | SHA-256 |
| --- | --- |
| `cos-qvm` | `835799ca13948e09fc0de6544804220a85af1ddb1179c65351f825a2f756f206` |
| `cos-runtime` | `79aabc9263a0fdc45420cadbef10b2aaf6bf49ca1a1e8210df6b46d80e39b1c5` |
| `isi-connector` | `b486937b66c1f03e83348297123f67a41194043343a0cc7753f60bb10644fc8f` |
| source archive | see `artifacts/release/SHA256SUMS` (regenerated with the tag) |

Verify:

```bash
cd artifacts/release && sha256sum -c SHA256SUMS
git tag -v ecosystem-v1   # or: git show --stat ecosystem-v1
```

`cos-qvm --version` reports `COS-QVM 0.4.0 / Policy: COS-PQC-0.2`. The other two
are services and exit without a token by design (fail closed).

Publishing this checkpoint to GitHub still requires an owner force-push (see
`preservation-and-security.md` §3.3): the workspace has no push credentials, and
`origin/main` continues to serve the pre-rotation history until that happens.
