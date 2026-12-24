# Omnibot Buddy Tool Fabric v1

Date: 2026-11-25
Base checkpoint: `avatar-engine-v1` (`6c0925a`)
Status: implemented, unit/API tested and browser-verified. Real third-party
reads were exercised; no real account write was performed. Not deployed; nothing
pushed. External execution is not autonomous: every non-read action needs an
explicit approval.

## What this milestone adds

Tool Fabric is the secure execution and integration layer under the existing
assistant. It is not a second assistant and it does not replace the Intelligence
Engine. The planner still decides what to do; the fabric only executes what it
is allowed to execute and records what happened.

- Per-workspace encrypted connector store (`<workspace>.toolfabric.enc.json`).
- Reusable adapters: GitHub and a read-only generic HTTP connector.
- Capability catalog per connector: action class (`read`, `write`, `delete`,
  `send`), required scope, required parameters and risk explanation.
- Read actions run immediately. Everything else becomes `pending_approval`.
  Approval needs the `send` permission; creation and credentials need `admin`;
  merely requesting an action needs `read`.
- Execution receipts with requester, approver, workspace, connector, action,
  permission, result, HTTP status, latency, timestamp and evidence.
- Idempotency keys: a repeated request returns the existing action and receipt
  instead of contacting the provider again.
- Failure protection: request timeout, per-connector rate limit with a
  cooldown, circuit breaker after repeated failures, approval expiry, credential
  revocation and private-network blocking (opt-in only for tests).
- Secrets live only inside the encrypted document. They are never serialized
  into connector views, receipts, assistant evidence, logs or prompts.
- The assistant has one read-only fabric tool, `integrations.status`, which
  reports connector count, scopes/state and the approval queue. No assistant
  path can approve or execute an action.

## Architecture

New package `runtime/toolfabric`:

| Piece | Responsibility |
| --- | --- |
| `Service` | Connector CRUD, credential set/revoke, `Execute`, `Approve`, `Reject`, `ExecuteApproved`, receipts, summary. |
| `Adapter` | `Actions()` + `Run()` for a connector kind. GitHub implements `repo.get`, `issues.list` (read) and `issue.create`, `issue.comment` (write). HTTP implements `http.get` only. |
| `Store` | AES-256-GCM envelope, per-workspace data key, atomic writes, capped actions/receipts. |
| Policy | Scope check, parameter validation, URL validation, rate limit, circuit breaker, approval expiry. |

Connector API (`cmd/isi-connector/integrations.go`):

```
GET    /v1/workspaces/{ws}/integrations
POST   /v1/workspaces/{ws}/integrations
POST   /v1/workspaces/{ws}/integrations/{id}/test
POST   /v1/workspaces/{ws}/integrations/{id}/credentials
DELETE /v1/workspaces/{ws}/integrations/{id}/credentials
POST   /v1/workspaces/{ws}/integrations/actions
GET    /v1/workspaces/{ws}/integrations/actions
POST   /v1/workspaces/{ws}/integrations/actions/{id}/approve
POST   /v1/workspaces/{ws}/integrations/actions/{id}/reject
POST   /v1/workspaces/{ws}/integrations/actions/{id}/execute
GET    /v1/workspaces/{ws}/integrations/receipts
```

The fabric store is inventoried by the Preservation Manager and included in
workspace key rotation (`tools_before` / `tools_after`, `tools_rotated`).

UI (`/integrations`): connector list with scope/state, credential replace,
per-connector test, action composer (read runs immediately; write shows
"Request approval"), approval queue with approve/reject/execute, receipts with
evidence and failure text, and the policy summary. Navigation adds
`Integrations` after `AI connections`.

## Verification

| Check | Result |
| --- | --- |
| `gofmt -w runtime/toolfabric cmd/isi-connector` | clean |
| `go vet ./...` | exit 0 |
| `go test ./...` | all packages pass |
| `npm run typecheck` | exit 0 |
| `npm run build` | exit 0 |
| Real public read through the fabric (`http.get https://httpbin.org/get`) | `ok`, HTTP 200, 242 ms, bytes/content-type recorded |
| Real GitHub read attempt (`repo.get octocat/Hello-World`) | provider HTTP 403, rate limit exhausted on the shared egress IP, recorded as a failed receipt with GitHub's message |
| Approved write attempt with a deliberately invalid GitHub credential | approval recorded, provider HTTP 401 `Bad credentials`, recorded as a failed receipt with the approver |
| Credential revoked, then approved action executed | HTTP 409 `connector credential is missing or revoked`; action stays `approved`, nothing is sent |
| Key rotation | fabric store rotated, `tools_before`/`tools_after` recorded |
| Preservation inventory | `Integrations (default)` present with 3 connectors / 5 queue items / 3 receipts at snapshot time |
| Assistant routing | "Which integrations are connected and what needs approval?" → intent `integrations`, tools `workspace.briefing` + `integrations.status`, verdict `verified` |
| Browser, desktop 1440×900 | page renders connectors, composer, queue and receipts; no console errors |
| Browser, mobile 390×844 | no horizontal overflow (`scrollWidth == clientWidth == 375`); approval queue and receipts stack correctly |

Tests added:

- `runtime/toolfabric/toolfabric_test.go` (12 tests): immediate read and
  idempotency, approval + execute-once, revocation, rate limit and circuit
  breaker, timeout receipt, scope enforcement, secret containment, workspace
  isolation, unsafe target rejection (private network/metadata), approval
  expiry, blocked receipt.
- `cmd/isi-connector/integrations_test.go`: admin-only connector creation,
  secret redaction, analyst read, sensitive prepare `202`, analyst approve and
  execute `403`, owner approve/execute, exactly one provider write, duplicate
  idempotency, revoked credential `409`, cross-workspace isolation, receipts
  without secrets.
- `runtime/intelligence/intelligence_test.go`: `TestPlanRoutesIntegrationQuestions`.

## Honest limitations

- No real third-party **write** was performed. There was no GitHub token for a
  controlled account; the write path was verified up to the provider rejecting
  the deliberately invalid credential (401). The fabric therefore did not
  create an issue anywhere.
- The GitHub **read** did not succeed: the shared cloud egress IP had exhausted
  GitHub's unauthenticated quota (`403`, rate limit 0/60). The successful real
  read used httpbin.org. Re-running with a token or after the quota resets is
  the remaining provider check.
- No vendor model credential is available. The assistant routing test used the
  local stub profile, which proves routing and evidence, not a commercial model.
- The verifier checks consistency with recorded evidence, not external truth.
- `audit/` records the state at commit time; screenshots are in the ignored
  `artifacts/screenshots/` folder.

## Preservation

Prior milestones remain intact: `partnership-v1`, `bd-intelligence-v1`,
`autonomous-growth-v1`, `enterprise-identity-v1`, `enterprise-command-center-v1`,
`omnibot-assistant-v1` (`31f50a8`), `intelligence-engine-v1` (`d865bf5`) and
`avatar-engine-v1` (`6c0925a`). This milestone was built on `6c0925a` rather
than `d865bf5` so the 3D companion milestone would not be erased.

This milestone is additive: assistant behaviour changes only by gaining the
read-only `integrations.status` tool and the `integrations` planner intent.

## Final console review addendum (2026-11-25)

Three gaps from the review were closed additively; no existing connector,
credential, receipt, configuration or assistant capability was removed or
rewritten.

- **Capability negotiation before activation.** `Service.Negotiate` asks the
  adapter for its catalog, intersects it with the connector's declared scopes and
  records `capabilities`, `negotiation` and `activated` on the connector. It
  never contacts the provider, so it can run before a credential exists; a scope
  change invalidates the agreement and forces fresh negotiation. `POST
  /v1/workspaces/{ws}/integrations/{id}/negotiate` requires admin. Connectors
  created before this milestone are negotiated lazily on first use.
- **Prepare before execution.** `Service.Prepare` returns a preview without a
  provider call and without recording an action or receipt: action, class, scope, negotiated capability, method, endpoint, redacted
  parameters, missing parameters, credential need, circuit state, rate-limit
  remaining, approval requirement, blockers and a SHA-256 digest of the exact
  request. `POST /v1/workspaces/{ws}/integrations/prepare` records no action and
  no receipt. `PENDING_APPROVAL` actions store the same digest.
- **Evidence-backed statuses and signed receipts.** Every receipt now carries
  `status` (`SUCCEEDED`, `FAILED`, `REJECTED`, `PENDING_APPROVAL`, `UNKNOWN`) next
  to the legacy `outcome`. Provider HTTP errors are `FAILED`; timeouts and
  transport failures with no response are `UNKNOWN`; policy blocks, rate limits
  and rejections are `REJECTED`. Each receipt is signed with HMAC-SHA256 using a
  per-installation key derived from the master key (never stored with the data)
  and a public `signer_key_id`; `GET
  /v1/workspaces/{ws}/integrations/receipts/{id}/verify` recomputes it. A changed
  field or a different key fails verification.

### Checklist with evidence

| Component | Verification | Where |
| --- | --- | --- |
| Connector isolation | Two workspaces see no shared connectors or receipts; cross-workspace verify is 404 | `TestWorkspacesAreIsolated`, `TestToolFabricReadApprovalAndIsolation`, `TestToolFabricNegotiationPrepareAndSignedVerification` |
| Encryption at rest | AES-256-GCM envelope, per-workspace data key wrapped by the master key; plaintext absent from disk | `TestSecretsStayOutOfAPIViewsAndFiles` |
| API key management | Add, replace, revoke; rotation re-encrypts the fabric store | `TestRevokedCredentialStopsImmediately`, E2E setup step, `handleWorkspaceRotateKey` coverage |
| Scope enforcement | Action scope must be declared and inside the negotiated set | `TestScopeMustBeDeclared`, `TestNegotiationLimitsOperationsToDeclaredScopes` |
| Read operations cannot write | A read receipt on a read-only connector sends no write; write preview on it is blocked | `TestReadExecutesImmediatelyAndIsIdempotent`, `TestPrepareDescribesTheRequestWithoutRunningIt` |
| Prepare operations | Preview shows endpoint, digest, blockers; no provider call, action or receipt | same test plus API test |
| Execute operations | Sensitive action returns `PENDING_APPROVAL`; approve and execute need `send` | `TestSensitiveActionNeedsApprovalAndRunsOnce`, API test |
| Idempotency | Replayed key returns the same action and receipt; provider is not called twice | `TestReadExecutesImmediatelyAndIsIdempotent`, E2E replay |
| Rate limiting | Per-class window returns `REJECTED` with a receipt | `TestRateLimitAndCircuitBreaker`, `TestRateLimitedReceiptIsRejected` |
| Circuit breakers | Repeated failures open the breaker; retry is rejected and recorded | `TestRateLimitAndCircuitBreaker`, `TestReceiptIsWrittenForBlockedCalls` |
| Audit receipts | Requester, approver, connector, action, class, HTTP status, latency, evidence, error and signature | all receipt tests, E2E verify steps |
| Rollback / preservation | Snapshot taken after this change; prior tags untouched | `scripts/isi-preserve.sh --snapshot` |
| Integration negotiation | Capabilities discovered and limited to declared scopes before activation | `TestNegotiationLimitsOperationsToDeclaredScopes`, E2E |
| Credential ownership | Missing user credential fails closed; no platform credential fallback exists in the fabric | `TestRevokedCredentialStopsImmediately`, `TestNegotiationLimitsOperationsToDeclaredScopes` |
| Evidence statuses | `SUCCEEDED`, `FAILED`, `REJECTED`, `PENDING_APPROVAL`, `UNKNOWN` all produced | `TestTimeoutIsRecordedAsAFailure`, `TestProviderFailureIsAFailedReceipt`, `TestRateLimitedReceiptIsRejected`, approval tests |

### End-to-end run

`scripts/isi-toolfabric-e2e.sh` drives user request → planner → fabric →
negotiation → scope validation → prepare → approval → execution → provider
response → independent verification → signed receipt against a running
connector. Against the live connector on `:8613` with workspace `default`:

| Step | Result |
| --- | --- |
| Planner routing | intent `integrations`, tools `workspace.briefing,integrations.status`; no verdict because 0 of 39 model connections were ready |
| Negotiation | adapter `omnibot-adapter/v1/github`, activated, capabilities `repo.get,issues.list`, 2 unsupported actions reported |
| Prepare read | ready, `GET https://api.github.com/repos/octocat/Hello-World`, digest `sha256:8600fadb…` |
| Read execution | `FAILED`, provider HTTP 403, GitHub rate-limit message recorded verbatim for the shared egress IP |
| Idempotent replay | same receipt `rcp_492d6349ef21a8a7`, provider not called twice |
| Receipt verification | `verified: true`, HMAC-SHA256 over the stored fields |
| Prepare write | ready, approval required, digest `sha256:995c1458…` |
| Request write | HTTP 202, `PENDING_APPROVAL` |
| Approve then execute | approved by owner; execution `FAILED`, provider HTTP 401 `Bad credentials` (deliberately invalid credential) |
| Write receipt verification | `verified: true` |
| Rejection path | second request awaited approval, reject returned `200`, action `REJECTED` |
| Structural checks | 18 passed, 0 failed |

UI review at `/integrations`: negotiated capabilities and activation are shown per
connector, the prepare panel renders endpoint, class, scope, approval need, rate
limit, circuit, timeout, digest and blockers, receipts show the five-state status
with a verify button and signer key. Desktop 1440×900 and mobile 390×844
(`scrollWidth == clientWidth == 375`) were inspected. The only overlay is the
Next.js dev portal badge; it is not part of the page. Legacy receipts written
before statuses existed render as `SUCCEEDED/FAILED (legacy)` from their original
outcome rather than being relabelled.

Checks run: `go vet ./...` (exit 0), `go test ./...` (all pass),
`npm run typecheck` (exit 0), `npm run build` (exit 0), the E2E script (exit 0).
This addendum is not committed or pushed; `tool-fabric-v1` remains the last tag.

Remaining honest limits: the GitHub read still fails on the shared IP's
unauthenticated quota, and no real write exists anywhere because the only write
credential is deliberately invalid. Receipt signing proves the record was not
altered after storage; it does not prove the provider's claim is true.

## Android delivery and fabric corrections (2026-11-25)

The Android client was pointing only at the retired quantum `/evaluate`
endpoint, so none of Omnibot Buddy or Tool Fabric was reachable from a phone.
This delivery wires it without removing the existing screen.

* `android/app/src/main/java/cos/OmnibotShell.kt` adds a two-tab shell. The
  existing `FlagshipChatDashboard` remains the first tab; the second embeds the
  Omnibot Buddy console in a WebView with cookies, DOM storage and JavaScript
  enabled, file/content access disabled, mixed content blocked and non-HTTP(S)
  navigation refused.
* `MainActivity` persists the console URL in app preferences and defaults to
  `http://10.0.2.2:3003` (the emulator host). An operator can point it at a LAN
  address or an HTTPS deployment.
* `android/app/src/debug/res/xml/network_security_config.xml` permits cleartext
  only for debug builds; the release configuration still requires TLS.
* Version is now 1.1.0 (versionCode 2).

Two fabric bugs found while wiring the mobile flow were fixed:

* An idempotency key is now bound to the operation that first used it. Reusing
  it for a different action returns `400` instead of silently returning the
  earlier action.
* Replaying a key that belongs to a pending or approved action now returns
  `PENDING_APPROVAL` (HTTP 202) instead of `200` with an empty receipt.

Verified: `go test ./runtime/toolfabric ./cmd/isi-connector` passes (including
`TestIdempotencyKeyIsBoundToTheOperation` and
`TestReplayingAPendingActionKeepsAskingForApproval`); the end-to-end script was
re-run against the rebuilt live connector; `./gradlew assembleDebug` succeeded;
`aapt2 badging` reports package `com.isi.legion.launcher`, versionCode 2,
versionName 1.1.0, minSdk 26, targetSdk 34, only INTERNET plus the framework's
dynamic-receiver permission; `apksigner verify` reports the debug certificate;
the dex contains `cos.OmnibotShellKt` and `OmnibotConsole`. The APK was **not**
launched on a device or emulator here, and the console URL must be hosted by the
operator. The package is debug-signed.
