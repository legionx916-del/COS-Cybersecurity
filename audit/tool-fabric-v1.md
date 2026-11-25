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
