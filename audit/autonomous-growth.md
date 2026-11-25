# Autonomous Business Growth and Multi-Tenant Workspaces

Date: 2026-11-25
Checkpoint: `autonomous-growth-v1`, built on `bd-intelligence-v1` (`4b1ecd9`)
Preserved: `partnership-v1` (`97ad953`), 39 AI profiles, 12 legacy provider IDs,
every connector route, the encrypted store format, the approval gate and the
append-only audit trail.

This phase adds four things and changes none of the existing ones: tenant
workspaces, negotiation and agreement records, expected-versus-realized
financial tracking, an attributed market-signal log and a deterministic
next-best-action queue that prepares drafts but never sends them.

---

## 1. Workspaces (the multi-business requirement)

Each workspace is a **separate encrypted store file**, not a filtered view of one
document. That choice is deliberate: a query bug can select the wrong rows, but
it cannot cross a file boundary it was never given.

| Concern | How it is separated |
| --- | --- |
| Opportunities, drafts, proposals, campaigns, deals, negotiations, signals | One `partnership.enc.json` per workspace, AES-256-GCM, mode `0600`, directory `0700` |
| Mailbox authorizations | Stored in that workspace's own record file |
| Suppression list | Per workspace |
| Audit trail | Per workspace, append-only |
| Thesis, raise profile, forecasts | Per workspace |

The tenant list lives in an encrypted index (`workspaces.enc.json`). The
pre-existing partnership store keeps its exact path and becomes the **default
workspace**, so an existing installation opens with all of its saved records
unchanged.

```
GET    /v1/workspaces              # list + per-workspace counts
POST   /v1/workspaces              # {name, actor}
GET    /v1/workspaces/{ws}         # one workspace + counts
*      /v1/workspaces/{ws}/partnership/...   # the whole module, per tenant
```

The scoped prefix re-mounts every existing partnership and business-development
handler against that workspace's service. There is no second implementation to
drift: the handler code, validation, approval gate and audit writer are the same
functions the default routes use.

### 1.1 What multi-tenancy does and does not mean here

- **Data isolation: done.** Separate files, separate services, separate audit.
- **Authorization: not done.** The connector still has one shared
  `ISI_CONNECTOR_TOKEN`. Anyone holding it can read every workspace. Per-user
  authentication and per-workspace roles are the next security step, and this
  phase does not claim them.
- **Key separation: not done.** All workspaces are encrypted with the same
  master key. A key compromise exposes every tenant; per-workspace keys are not
  implemented.
- **UI scope:** the business-development console can switch and create
  workspaces (`?ws=<id>`), and every request it makes is scoped. The outreach
  page (`/partnership`) still operates the default workspace only; that is
  stated on both pages rather than hidden.

---

## 2. Negotiations and agreements

`PUT /v1/partnership/negotiations/{opportunity_id}` records status
(`PREPARING`, `IN_DISCUSSION`, `TERMS_PROPOSED`, `AGREEMENT_SIGNED`, `STALLED`,
`ABANDONED`), discussed or agreed terms, the counterparty signatory, notes, and
for a signed agreement the reference and signing date.

Rules enforced in code:

- `AGREEMENT_SIGNED` requires an agreement reference **and** at least one
  recorded term; a bare "signed" record is rejected.
- Marking an agreement signed is the only automatic pipeline transition: the
  opportunity moves to `PARTNERED`. Nothing moves it back automatically.
- Every write appends `negotiation.recorded` with the terms count and reference.

---

## 3. Financial intelligence: expected versus realized

`Deal` gained `realized_cents`. The forecast now reports, per currency and for a
single-currency pipeline as a total:

| Figure | Meaning |
| --- | --- |
| `open_value_cents` | Deals in open stages |
| `weighted_cents` | Value × probability (the projection) |
| `won_value_cents` | Value of deals whose opportunity is `PARTNERED` |
| `contracted_cents` | Value of deals whose opportunity has a **signed agreement** |
| `realized_cents` | Sum of operator-recorded `realized_cents` |
| `variance_cents` | Contracted − realized |

Every response repeats that realized figures are operator inputs, not audited
invoices or bank records, and that the weighted number is a planning figure. A
realized value above the contract value is allowed but reported as a warning.
Currencies are still never summed.

---

## 4. Market and competitor signals

`POST /v1/partnership/market-signals` stores one attributed observation:
`kind` (`competitor`, `market`, `funding`, `regulation`, `customer`),
organization, claim, source and an optional impact note.

- A signal without a source is rejected; the source must be an `http(s)` URL or
  the literal `operator-provided`.
- Claims are truncated, not expanded. There is no crawler and no model call.
- `GET` returns the signals with the documented kind list.

---

## 5. Next-best-action queue

`POST /v1/partnership/next-actions` ranks the open pipeline. Priority is a
weighted average of four components, default weights **fit 40 / urgency 30 /
value 20 / momentum 10**, all computed from stored records:

| Component | Source |
| --- | --- |
| fit | the recorded thesis match score (component dropped from the denominator when no thesis is saved) |
| urgency | approved draft 100, pending draft 80, overdue action 100, due action 70, negotiation in progress 70, silent thread 60, research gap 40 |
| value | recorded deal value, capped at 100 points in $10k steps |
| momentum | stage: identified 20 → partnered 100 |

Each row states the action in plain words, the reasons that produced it, the
component breakdown and the draft it refers to. The report also lists the
criteria and any warnings (no thesis, no recorded values).

`POST /v1/partnership/next-actions/prepare` then prepares the message behind a
chosen action through the existing `CreateDraft` path:

- the result is always `PENDING_APPROVAL` with `requires_human_approval: true`;
- a second preparation is refused while a draft already covers the action;
- a record with no cited evidence is refused (`not enough recorded data`)
  because a message asserting fit would be unsupported;
- record-update actions (revenue, negotiation) are refused with a pointer to the
  right endpoint;
- every preparation is audited as `action.prepared`.

The queue **writes nothing** on the ranking call, **sends nothing** ever, and
does not claim to learn: it re-ranks from recorded state, so outcomes arrive
through sends, recorded responses and negotiations rather than through an
invented success metric.

---

## 6. Verification

### 6.1 Automated (32 tests pass, 8 new)

| Test | Holds |
| --- | --- |
| `TestWorkspacesIsolateRecordsCredentialsAndAudit` | Two tenants see only their own opportunities; a mailbox authorized in one leaves the other unconfigured; audit trails do not leak |
| `TestWorkspaceIndexIsEncryptedAndSurvivesReopen` | No plaintext workspace name on disk, index mode `0600`, records survive reopen, wrong key refused |
| `TestWorkspaceValidationAndLookup` | Empty/reserved/duplicate names rejected, unknown workspace reported |
| `TestNegotiationRequiresTermsAndAnAgreementReference` | Invalid status, signed-without-terms, signed-without-reference, unknown record rejected; signing moves the stage to PARTNERED; two audit entries |
| `TestMarketSignalsRequireAnAttributableSource` | Missing source, non-http source and unknown kind rejected; valid signal stored with its author |
| `TestNextActionsPrioritiseRecordedUrgency` | Approved draft, overdue high-value follow-up and pending draft produce the right kinds; archived record excluded; weights must sum to 100; sorted descending |
| `TestPrepareNextActionNeverSends` | Prepared draft is PENDING, carries the queue context, is refused by `Send`; second preparation refused; evidence gap refused |
| `TestForecastSeparatesContractedAndRealizedValue` | Contracted 1,000,000 / realized 0 / variance 1,000,000; realized 250,000 → variance 750,000; over-realization warns; negative realized rejected |

`go vet ./...` clean, `npm run typecheck` clean, `npm run build` emits both
`/business-development` (now accepting `?ws=`) and `/partnership`.

### 6.2 Live run (isolated directory and fresh key, port 8612)

| Step | Result |
| --- | --- |
| `GET /v1/workspaces` on a fresh install | one default workspace, 0 opportunities |
| `POST /v1/workspaces {"name":"Acme Growth"}` | 201, `slug: acme-growth` |
| Seed one opportunity in each workspace | default 1 / tenant 1, each list contains only its own organization |
| `PUT /v1/workspaces/{ws}/partnership/accounts/smtp` | tenant `smtp` configured; default `gmail`/`outlook`/`smtp` all unconfigured |
| Audit comparison | default: `opportunity.accepted`, `thesis.updated`; tenant: `opportunity.accepted`, `account.authorized` |
| Deal 1,000,000 cents + signed agreement | `contracts_signed:1`, contracted 1,000,000, realized 0, variance 1,000,000 |
| Deal realized 250,000 | realized 250,000, variance 750,000 |
| Signal without source | 400 "a source is required" |
| Signal with a source | 201, listed with its URL |
| `POST /next-actions` | Beta Labs `follow_up` priority 68 (overdue), Default Partner `record_realized_revenue` priority 44 |
| `POST /next-actions/prepare` | 201, `PENDING_APPROVAL`, `requires_human_approval:true` |
| `POST /drafts/{id}/send` | 409 |
| Workspace index on disk | `grep` for the workspace name returns 0 matches, mode `-rw-------` |

Console through the Next.js bridge: `/business-development?ws=…` 200,
`/partnership` 200, `/api/connect/workspaces` lists both tenants,
`/api/connect/workspaces/{ws}/partnership/opportunities` returns only the
tenant's organization, and `POST /api/connect/partnership/next-actions` returns
the queue in which the prepared draft now surfaces as `approve_or_edit_draft`
(priority 62).

---

## 7. Limits and explicit non-claims

- **No per-user authentication or tenant authorization.** One connector token
  reaches every workspace. Multi-tenancy here is data isolation at rest, not an
  access-control model.
- **One master key for all tenants.** Rotation is a single-key rotation.
- **The console was not visually inspected or clicked through.** Pages return
  200 through the bridge; layout and interactions are unverified.
- **No AI provider was connected**, so research remained operator-supplied;
  matching, forecasting, proposals and the action queue do not depend on a model.
- **No real Gmail or Outlook mailbox** was authorized, and no real delivery was
  attempted in this phase.
- **Workspace deletion, renaming and per-tenant limits are not implemented.**
  Creating a workspace is supported; destructive lifecycle operations are not.
- **Realized revenue is an operator input**, not reconciled against invoices.
- The `partnership-v1` and `bd-intelligence-v1` limitations (remote history,
  Firebase key revocation, real-mailbox verification) are unchanged.

---

## 8. Rollback

```
git checkout bd-intelligence-v1     # previous checkpoint
git checkout partnership-v1         # original outreach foundation
```

Store additions are optional fields, so older builds read a newer file; a write
through an older build drops the sections it does not know. Restore the data
file from backup when rolling back, and keep `data/` out of Git as it already is.
