# Partnership & Outreach Intelligence

Date: 2026-11-25
Module: `runtime/partnership`
Checkpoint tag: `partnership-v1`
Base: `37bdc46` (ecosystem checkpoint, 39 AI profiles intact)

This phase adds a business-development capability to ISI. It is a new package,
a new console page and new connector routes. It does not replace the AI
connection engine, discard an adapter, remove a provider profile or change a
saved configuration.

---

## 1. Why this is not an email template generator

The module is built around three rules that are enforced in code, not in copy:

1. **No unattributed people.** A contact must carry a source (a public URL
   supplied by the operator, `user-provided`, or `operator-provided`). Model
   output that proposes a person is discarded, and the discard is reported.
2. **No unsourced claims.** Every `Evidence` item needs a claim and a source.
   Evidence that cites a URL the operator did not supply is dropped. Without
   evidence, confidence is `unverified`/`low` and compatibility is not scored.
3. **No message leaves without a named human.** `Approve` is the only route to
   `APPROVED`, it requires a non-empty approver name, and `Send` refuses every
   other state. Edits reset approval.

Everything below is the implementation of those rules.

---

## 2. Architecture

| Layer | Responsibility | Files |
| --- | --- | --- |
| Records | Opportunities, contacts, drafts, suppressions, audit, accounts | `models.go`, `store.go` |
| Research | Public-source ingestion, analysis, schema validation, sanitisation | `research.go`, `fetch.go` |
| AI reasoning | Prompts through the Universal AI Connection Engine | `reason.go` |
| Drafting | Approach/tone templates, AI refinement, compliance footer | `draft.go` |
| Pipeline | Approval, duplicate/suppression/limit checks, responses, analytics | `service.go` |
| Email SDK | Adapter interface, registry, account status, OAuth refresh | `providers.go`, `emailmsg.go` |
| Adapters | Gmail API, Microsoft Graph, SMTP relay | `gmail.go`, `outlook.go`, `smtp.go` |
| API | Token-guarded connector routes | `cmd/isi-connector/partnership.go` |
| Console | Research → pipeline → draft/approve/send → mailboxes | `components/OutreachPanel.tsx`, `app/partnership/page.tsx` |

The module reuses the existing connection engine rather than duplicating it:
`partnership.NewEngineReasoner(engine)` routes research and refinement prompts
through `Engine.Orchestrate`, so the same discovery, routing, verification and
redaction rules apply.

### 2.1 Extensibility

`RegisterEmailProvider(name, factory)` is the email equivalent of the AI
adapter registry. A new provider is one `EmailProvider` implementation plus one
registration; the pipeline, approval gate, limits, suppression, duplicate
protection and audit are unchanged. Duplicate registration is rejected rather
than silently replacing an adapter.

```go
partnership.RegisterEmailProvider("postmark", func(client *http.Client) partnership.EmailProvider {
    return myAdapter{client: client}
})
```

---

## 3. Storage and privacy

- One AES-256-GCM document at `data/partnership.enc.json` (mode `0600`,
  gitignored via `data/`), encrypted with the same 32-byte master key the
  credential store uses.
- A wrong key or corrupt file fails at startup and the connector disables only
  this module (the AI routes keep working and partnership routes answer `503`
  with the real reason). Nothing is silently reset.
- OAuth tokens, SMTP passwords and client secrets live in that encrypted store.
  `AccountStatus` exposes only booleans (`has_access_token`, `has_password`),
  the mailbox address, scopes, expiry and non-secret settings (`host`, `port`,
  `tls`, `username`).
- Test proof: `TestRecordsAreEncryptedAtRest` writes a contact and a token, then
  asserts neither the address, the person's name nor the token appears in the
  file, and that a different key cannot open it.

---

## 4. Research and anti-fabrication controls

Input (`POST /v1/partnership/research`): organization, website, industry,
category, operator notes, up to four public source URLs, and zero or more
contacts each with a source.

Controls:

| Control | Behaviour | Test |
| --- | --- | --- |
| SSRF guard | Only `http`/`https`; refuses userinfo, redirects > 3, and any host resolving to private/loopback/link-local addresses | `TestFetcherRefusesPrivateAddresses` |
| Bounded read | 512 KiB per source, visible text extracted, script/style removed | source fetched in research test |
| Contact provenance | Contact without a source is dropped and listed in `dropped_contacts` | `TestResearchRequiresAttributableContactsAndSources` |
| Model-invented contacts | Any contact returned by the model is discarded; warning says how many | same |
| Evidence provenance | Claim with empty source, or a source not supplied by the operator, is dropped with a warning | same |
| Honest fallback | No AI backend → `method: operator-supplied`, `confidence: unverified`, compatibility 0, no assessment invented | `TestResearchWithoutAIBackendIsLabelledOperatorSupplied` |
| Re-sanitisation | `AcceptResearch` re-checks every contact, evidence item, score and confidence, so an edited API payload cannot inflate them | `TestRecordsAreEncryptedAtRest` + accept path |

`AcceptResearch` refuses to create a duplicate organization and returns the
existing record (`created: false`) instead.

---

## 5. Outreach pipeline and safety rails

States: `PENDING_APPROVAL → APPROVED → SENT → REPLIED|BOUNCED`, plus
`DECLINED`, `CANCELED`. Opportunity stages: `IDENTIFIED`, `QUALIFIED`,
`CONTACTED`, `ENGAGED`, `PARTNERED`, `DECLINED`, `ARCHIVED`.

| Rail | Implementation |
| --- | --- |
| Explicit approval | `ApproveDraft` requires a non-empty name; `Send` requires `APPROVED` + approver + timestamp |
| Edit invalidates approval | `UpdateDraft` resets to `PENDING_APPROVAL`, clears approver, increments `edits` |
| Unsubscribe footer | Appended at generation; `ApproveDraft` and `Send` both refuse a body without an unsubscribe instruction |
| Suppression list | Email or domain; checked at draft creation and again at send; created by operator action, unsubscribe recording and hard bounces |
| Duplicate protection | Same recipient + same opportunity within the window (default 30 days) is refused |
| Sending limit | Per provider per UTC day (default 20) |
| No auto-contact | Nothing in the module sends on a timer; `scheduled_for` only marks a follow-up as due in analytics |
| Audit trail | `opportunity.accepted`, `draft.generated`, `draft.edited`, `draft.approved`, `draft.send_refused`, `draft.send_failed`, `draft.sent`, `draft.response_recorded`, `suppression.added`, `account.authorized/removed`, `provider.verified` |
| Secret redaction | Provider errors are scrubbed of the account's tokens/password before storage or display; bearer-shaped strings are redacted in audit detail |

Draft generation supports eight approaches (`professional_introduction`,
`strategic_partnership`, `investment_inquiry`, `technology_integration`,
`business_development`, `follow_up`, `meeting_request`,
`collaboration_proposal`) and four tones (`professional`, `formal`, `friendly`,
`direct`). The AI refinement step may only rephrase documented facts: it is
given the opportunity facts, must return JSON, and its output is rejected if it
is empty, too long or contains an unfilled placeholder.

---

## 6. Email integrations

| Provider | Method | Verify (real request) | Send |
| --- | --- | --- | --- |
| `gmail` | OAuth 2.0 access token; refresh supported | `GET /gmail/v1/users/me/profile` | `POST /gmail/v1/users/me/messages/send` with RFC 822 base64url |
| `outlook` | Delegated OAuth (`Mail.Send`) | `GET /v1.0/me?$select=mail,userPrincipalName,displayName` | `POST /v1.0/me/sendMail` |
| `smtp` | Authorized relay, STARTTLS/TLS, optional AUTH | TCP + EHLO + STARTTLS + AUTH | `MAIL FROM`/`RCPT TO`/`DATA` |

Safety details:

- Plaintext SMTP is refused for any non-loopback host.
- Gmail/Graph token refresh requires the OAuth client id that authorized the
  mailbox; there is no fabricated token path.
- Missing mailbox → `428` with an actionable message, not a fake success.
- A provider response without a message id is reported as unproven (Gmail) or
  as "accepted by Graph" without inventing an id (Graph returns no message id).

### 6.1 Verified today

- **SMTP**: the test starts a real SMTP server on loopback and asserts the
  delivered bytes contain the `To`, `Subject` and footer; the live connector run
  did the same through the HTTP API (see §8).
- **Gmail**: adapter exercised against an HTTP server implementing the
  documented profile/send contract, including bearer header, base64url raw
  message and message-id parsing. It has **not** been run against Google with a
  real mailbox.
- **Outlook**: adapter exercised against an HTTP server implementing the Graph
  contract, including the `$select` verify call and the `sendMail` payload. It
  has **not** been run against Microsoft with a real mailbox.

No Gmail or Microsoft account was available in this workspace, so vendor-level
verification is an owner step: authorize a mailbox, `PUT` the token to
`/v1/partnership/accounts/{gmail|outlook}`, then `POST
/v1/partnership/providers/{name}/verify` and read the result.

---

## 7. API

All routes inherit the connector's `X-ISI-Token` guard and `no-store` header.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/v1/partnership/opportunities` | Pipeline records |
| POST | `/v1/partnership/opportunities` | Accept a reviewed research result |
| POST | `/v1/partnership/opportunities/{id}/stage` | Move stage |
| POST | `/v1/partnership/research` | Research an organization |
| GET/POST | `/v1/partnership/drafts` | List / generate drafts |
| PATCH | `/v1/partnership/drafts/{id}` | Edit (resets approval) |
| POST | `/v1/partnership/drafts/{id}/approve` | Named human approval |
| POST | `/v1/partnership/drafts/{id}/send` | Deliver an approved draft |
| POST | `/v1/partnership/drafts/{id}/response` | replied / bounced / declined / unsubscribed |
| GET | `/v1/partnership/providers` | Registered adapters, safe account status, limits |
| POST | `/v1/partnership/providers/{name}/verify` | Real connection test |
| PUT/DELETE | `/v1/partnership/accounts/{name}` | Store/remove mailbox authorization |
| GET/POST | `/v1/partnership/suppressions` | Do-not-contact list |
| GET | `/v1/partnership/analytics` | Counts and response rate |
| GET | `/v1/partnership/audit?limit=` | Audit trail, newest first |

---

## 8. Verification log

Local checks (all run in this workspace):

```
go test -count=1 ./runtime/partnership/      ok — 15 tests
go vet ./runtime/partnership ./cmd/isi-connector   clean
go test -count=1 ./...                       pass
npm run typecheck                            pass
npm run build                                /partnership emitted (ƒ dynamic)
```

Live connector run (`127.0.0.1:8610`, rebuilt binary, existing 39 profiles
restored, loopback SMTP sink on `127.0.0.1:2526`):

| Step | Result |
| --- | --- |
| `POST /providers/gmail/verify` | `428` — "gmail has no authorized mailbox" (no fake connection) |
| `PUT /accounts/smtp` | `200`; status exposes host/port/tls, no credential |
| `POST /providers/smtp/verify` | `200`; `reachable: true`, `authenticated: false`, `smtp://127.0.0.1:2526` |
| `POST /research` (Northwind AI) | `200`; `method: operator-supplied`, `ai_failed: true`, `confidence: unverified`, 1 attributable contact, warnings named the missing AI profile |
| `POST /opportunities` | `201`, stage `IDENTIFIED`, contact id assigned |
| `POST /drafts` | `201`, `PENDING_APPROVAL`, `requires_human_approval: true`, footer present |
| `POST /drafts/{id}/send` before approval | `409` — explicit human approval required |
| `POST /drafts/{id}/approve` with empty name | `409` |
| `POST /drafts/{id}/approve` ("Ilya Novak") | `200`, `APPROVED` |
| `POST /drafts/{id}/send` | `200`, `accepted: true`, `SENT`; sink received the message with `To: Dana Lee <dana@northwind.example>`, `From: owner@isi.example`, subject and unsubscribe footer |
| Second approved draft, same contact | `409` — duplicate outreach |
| `POST /drafts/{id}/response` (`replied`) | `REPLIED`; analytics `sent: 1`, `replied: 1`, `response_rate: 1` |
| `GET /audit?limit=7` | approval, send, refusal and response entries with actors |

---

## 9. Security completion status

The owner's criteria are tracked in
[`audit/preservation-and-security.md`](preservation-and-security.md) §3.5. In
summary:

| Criterion | Status |
| --- | --- |
| Both leaked project secrets rotated | **Done** for `COS_CORE_HMAC_SECRET` and `COS_ADMIN_SIGNATURE` (new values in `0600` `.env`). The Firebase service-account key is **not** revoked — owner-only action in Google Cloud. |
| New credentials outside Git | **Done** (`.env`, gitignored; verified with `scripts/scan-secrets.sh`). |
| `.env` excluded by `.gitignore` | **Done**. |
| History rewritten and independently scanned | **Done locally**; 0 matches across all reachable commits. |
| Clean-history branch verified locally | **Done** (`clean-history.bundle` verified). |
| Remote history replaced by a maintainer | **NOT DONE.** No force-push credential exists in this workspace. `origin/main` still serves `81cc4f1`, which contains both old literals. |
| Old credentials confirmed revoked | **Locally yes, remotely no.** Treat both old values as public until the force-push and the Firebase key deletion happen. Rotation limits the blast radius; it does not remove the literals from GitHub. |

This module does not change that: no credential is written to the repository,
and provider tokens are accepted only through the server-side API into the
encrypted store.

---

## 10. Limits and explicit non-claims

- **No vendor mailbox was verified.** Gmail/Graph evidence is protocol-level
  against faithful local servers, not Google/Microsoft endpoints.
- **No company data was scraped or discovered automatically.** The operator
  supplies sources; the fetcher only reads them. There is no web-search
  provider, no crawler and no purchased database.
- **No delivery receipts or inbox polling.** Delivery status is what the
  provider returned; replies and bounces are recorded by the operator (or by a
  future inbox adapter).
- **No AI vendor was called live in this phase.** The AI path is covered by a
  fake reasoner that validates the schema and the discard rules; the live run
  correctly reported the AI backend as unavailable.
- **No bulk sending.** One message per draft, one explicit approval per
  message, per-provider daily cap.

---

## 11. Rollback

The phase is additive and isolated:

```
git checkout 37bdc46 -- .          # restore the ecosystem checkpoint
# or, after the tag exists:
git checkout partnership-v1 -- .
```

Removing `runtime/partnership`, `cmd/isi-connector/partnership.go`,
`components/OutreachPanel.tsx` and `app/partnership/` returns the connector and
console to their previous behaviour; no existing file's behaviour depends on the
module. The data file `data/partnership.enc.json` is local state and is never
committed.

---

## 12. Business development layer

Checkpoint `bd-intelligence-v1` adds thesis matching, deal planning, pipeline
forecasting, follow-ups, proposals, a raise profile and approval-gated campaigns
on top of this module, without changing any route, record or adapter described
above. The new store sections are optional, so an existing
`data/partnership.enc.json` loads with them empty. See
`audit/business-development.md` for the method, the guarantees and the
verification log. `partnership-v1` remains the rollback point.
