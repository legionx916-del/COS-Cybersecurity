# ISI Universal AI Connection Engine

Status: implemented and verified against live endpoints on 2026-11-25.
Where it lives: `runtime/aiconnect` (engine), `cmd/isi-connector` (HTTP API),
`app/connect` + `components/ConnectionsPanel.tsx` (console UI),
`app/api/connect/[...path]/route.ts` (server-side bridge).

API keys are supported, but they are not the prerequisite for connecting: a
local runtime, an OAuth-delegated resource, an MCP server and an A2A agent all
connect without one.

---

## 1. Architecture

```
Console (/connect, browser)
        │  same-origin fetch, no credentials in the bundle
        ▼
Next.js bridge  app/api/connect/[...path]
        │  X-ISI-Token (server-side only)
        ▼
cmd/isi-connector  ── Encrypted Store (AES-256-GCM, 0600)
        │            └ Config Store (endpoint/model, 0600)
        ▼
runtime/aiconnect Engine
   discovery → authentication → capability negotiation → verification → routing
        │
        ├─ OpenAI-compatible   (OpenAI, OpenRouter, vLLM, LM Studio, llama.cpp, gateways)
        ├─ Anthropic Messages
        ├─ Google Generative Language
        ├─ Ollama              (no credential)
        ├─ MCP                 (HTTP JSON-RPC, tools)
        ├─ A2A                 (agent card + message/send)
        ├─ OAuth2 → OpenAI-compatible resource (refresh_token / client_credentials)
        └─ UNSUPPORTED declarations (native apps, browser sessions, webhooks)
```

### Connection states

`DISCOVERED → AUTH_REQUIRED → AUTHENTICATING → CONNECTED → VERIFIED`

Failure states: `UNAVAILABLE`, `UNSUPPORTED`, `AUTH_FAILED`, `PERMISSION_DENIED`,
`DEGRADED`.

`runtime/aiconnect/profile.go` holds the only permitted transitions, so an
adapter cannot promote a profile past a connection that never happened.
`CONNECTED` means a real request to the endpoint succeeded; `VERIFIED` means the
declared capabilities were exercised. `Execute` refuses any profile that is not
`CONNECTED`, `VERIFIED` or `DEGRADED`.

### Adapters and what each one proves

| Protocol | Endpoint probe (→ CONNECTED) | Verification (→ VERIFIED) | Credential |
| --- | --- | --- | --- |
| `openai-chat` | `GET /models` | non-stream completion + SSE stream when streaming is declared | `api_key` / `token` / custom header |
| `anthropic-messages` | `GET /v1/models` | Messages call + streaming probe | `x-api-key` |
| `gemini-generatecontent` | `GET /v1beta/models` | `generateContent` + `streamGenerateContent` | `x-goog-api-key` header, never a URL |
| `ollama-chat` | `GET /api/tags` | `/api/chat` + NDJSON stream | none (optional bearer) |
| `mcp-jsonrpc` | `initialize` + `tools/list` | `initialize`, `tools/list`; `tools/call` on demand | none / bearer / API key / custom header |
| `a2a-jsonrpc` | agent card at `/.well-known/agent.json` | card + `message/send` | none / bearer / API key |
| `openai-chat+oauth2` | token exchange, then `GET /models` | token exchange, completion, stream | `refresh_token` or `client_id`+`client_secret`; **no API key** |
| `unsupported` | — | — | refuses every operation with a reason |

### Credentials

- AES-256-GCM, one random nonce per write, whole file encrypted, mode 0600.
- Master key from `ISI_MASTER_KEY` (hex or `base64:`) or a generated
  `data/cos-master.key` (0600).
- `CredentialStatus` exposes only `configured`, field names and an 8-hex
  fingerprint. Values are never serialised into a response.
- Provider error bodies are redacted with the stored secrets before they reach
  state, logs or the API.
- Endpoint/model configuration is stored separately in `data/profiles.json`;
  secrets never go there.

### API (`cmd/isi-connector`, loopback, token required)

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/v1/health` | counts by state |
| GET | `/v1/profiles` | all profiles + state + capabilities |
| POST | `/v1/profiles` | register a custom/self-hosted profile |
| GET/PATCH | `/v1/profiles/{id}` | read / configure endpoint and model |
| POST/DELETE | `/v1/profiles/{id}/credentials` | store / remove the user's own credential |
| POST | `/v1/profiles/{id}/connect` | authenticate + discover |
| POST | `/v1/profiles/{id}/verify` | exercise declared capabilities |
| POST | `/v1/profiles/{id}/tools/call` | MCP `tools/call` |
| POST | `/v1/execute` | execute on a profile, or route automatically |
| POST | `/v1/stream` | SSE streaming |
| POST | `/v1/reconnect` | recover `UNAVAILABLE` / `DEGRADED` profiles |

Fail-closed: without `ISI_CONNECTOR_TOKEN` the process exits; without the header
every route returns 401.

---

## 2. Acceptance evidence

Run on 2026-11-25 against a protocol-accurate local endpoint
(`/v1/*`, `/api/tags`, `/api/chat`, `/mcp`, `/agent`) plus the automated suite in
`runtime/aiconnect/engine_test.go` (14 tests).

| Criterion | Evidence |
| --- | --- |
| API-key provider works with a user-supplied key | `openai` → `AUTH_REQUIRED` (no key) → key stored → `CONNECTED` (`models:["demo-model"]`, fingerprint `fb962bf8`) → `VERIFIED` (`generate, streaming`) → execute returned the provider's text |
| OAuth provider works without a separate API key | `TestOAuthRefreshTokenWithoutAPIKey`: refresh-token exchange against a token endpoint, then `GET /models` and a completion with `Authorization: Bearer <delegated>`; credential fields contain no `api_key` |
| A local Ollama instance connects without a cloud key | `ollama` → `CONNECTED` with `models:["llama3.2:latest"]` and no credential configured → `VERIFIED` (`generate, streaming`) → `local demo answer` |
| MCP server connects with its own auth method | no token → `AUTH_FAILED` (401); bearer token → `CONNECTED`, `tools:["mesh_status","echo"]` → `VERIFIED` (`initialize, tools/list`) → `tools/call` returned `tool echo: {"text":"mesh"}` |
| A2A agent connects with its own auth method | `CONNECTED` with agent card `Demo Agent` → `VERIFIED` (`agent-card, message/send`) → `demo agent completed the request` |
| Unsupported authentication is reported honestly | `cursor`, `copilot`, `kimi`, `hermes`, `claude-code`, `codex`, `opencode`, `browser-integration`, `webhook` are `UNSUPPORTED` with a reason; connect and credential-setting are refused |
| Failed connections never appear successful | wrong key → `AUTH_FAILED`; `Execute`/`Verify` return `ErrNotConnected`; the rejected key is absent from the error and state reason (redacted) |
| Existing integrations remain functional | the twelve legacy provider IDs still resolve through `providers.NewRegistry()` and now report real state; `runtime/llm.go:Call` routes Ollama through the engine |
| All credentials remain protected | store file is 0600, contains neither the plaintext value nor the field name; wrong master key fails to decrypt; `credentials.enc.json` plaintext scan returned 0 matches |
| Configuration survives a restart | connector restarted: `openai` and `mcp` restored endpoint, model and credential presence, with state `DISCOVERED` and reason "saved configuration restored; connect to establish a real connection" |
| Routing honours capability requirements | verified profile preferred over connected; `streaming` requirement excludes non-streaming profiles; an impossible context requirement yields `ErrNotConnected` |
| Recovery after an outage | `TestReconnectRecoversAfterOutage`: 502 → `UNAVAILABLE`, endpoint recovers, `Reconnect` → `CONNECTED` |

Streaming through the whole stack (`POST /v1/stream` and the console bridge):

```
{"delta":"demo "}
{"delta":"stream "}
{"delta":"ok"}
{"done":true}
```

### Documented limitations (reported, never hidden)

- **OAuth**: `refresh_token` and `client_credentials` grants only. Interactive
  authorization-code/PKCE and device-code flows are not implemented.
- **MCP**: HTTP JSON-RPC transport only; stdio servers are not spawned. MCP
  exposes tools, so it is `UNSUPPORTED` for text generation by design.
- **A2A**: `message/send` only; `message/stream` is not implemented.
- **Native applications and browser sessions**: no UI automation, no session
  reuse. Presence of an app or a signed-in browser is not treated as permission.
- **No real provider account was used.** Verification ran against local
  endpoints that implement the documented wire protocols. Real OpenAI,
  Anthropic, Gemini and OAuth accounts were not available in this environment,
  so no billable request was made and no provider claim is made beyond protocol
  conformance.
- **No physical device or emulator** was available for the Android client; it
  was not modified in this phase.

---

## 3. Running it

```bash
# 1. Connector (loopback, token required)
export ISI_CONNECTOR_TOKEN="$(openssl rand -hex 24)"
go run ./cmd/isi-connector          # 127.0.0.1:8610, data/ is gitignored

# 2. Console, with the same token available to the server
export ISI_CONNECTOR_URL="http://127.0.0.1:8610"
npm run dev                          # http://localhost:3003/connect

# 3. Checks
go test ./runtime/aiconnect
bash scripts/scan-secrets.sh
```
