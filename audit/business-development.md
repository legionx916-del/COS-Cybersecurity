# Business Development Intelligence

Date: 2026-11-25
Module: `runtime/partnership` (business-development layer)
Checkpoint: `bd-intelligence-v1`, built on `partnership-v1` (`97ad953`)
Base preserved: 39 AI profiles, 12 legacy provider IDs, every connector route,
the encrypted store format, the approval gate and the existing audit trail.

This layer turns the outreach module into a partnership and business-development
centre. It is additive: no existing route, record type, provider adapter,
configuration or saved file changed shape. An existing `partnership.enc.json`
loads unchanged with the new sections empty.

---

## 1. What was added

| Capability | Where | Enforced rule |
| --- | --- | --- |
| Strategic partnership matching | `Match`, `scoreOpportunity` in `bd_service.go` | Score is arithmetic over recorded fields; reasons and gaps name the fields |
| Partnership opportunity discovery (ranking) | `Match` over the existing pipeline | A candidate with no cited claim is excluded when the thesis requires evidence |
| Company and investor research | existing `Research` + thesis matching | Contacts and claims without a source are still dropped |
| Investor outreach and fundraising communications | `RaiseProfile`, investor-category proposals | The module adds no round, amount or traction of its own |
| Business proposal generation | `GenerateProposal` | Refuses when the record holds neither evidence nor a documented overlap |
| Personalized email campaigns | `Campaign`, `PlanCampaign` | Planning only creates `PENDING_APPROVAL` drafts; each needs its own approval |
| Follow-up scheduling and relationship management | `Deal.NextAction*`, `FollowUps` | Overdue and silent-thread lists are derived, never guessed |
| Partnership pipeline forecasting | `Deal`, `Forecast` | Values are operator-entered; probabilities use a documented stage table |
| Contact and organization intelligence | `Contacts`, `Contactable`, evidence counts in `Match` | Counts only; no inferred emails or roles |
| Human-controlled negotiation and communication | existing approval gate | Unchanged and still the only path to a send |

### 1.1 Matching method

`POST /v1/partnership/match` scores every open opportunity out of 100 against the
saved thesis:

- **sector** (default 40 points) – share of thesis sectors that appear verbatim in
  the record's industry, category, summary, notes, benefits or evidence;
- **capability** (default 30) – share of thesis capabilities that appear in the
  same text;
- **compatibility** (default 20) – the compatibility the record already carries,
  scaled to the weight;
- **evidence** (default 10) – up to three cited claims.

Weights must sum to 100 and are stored with the thesis. A thesis that names no
sectors or capabilities removes that component from the denominator instead of
scoring it as zero, and the report says so. Every result carries `reasons`
(which recorded field scored) and `gaps` (what is missing). There is no model in
this path: the same records always produce the same ranking.

### 1.2 Forecast method

`Forecast` weights operator-entered values by a documented stage table
(IDENTIFIED 10%, QUALIFIED 25%, CONTACTED 40%, ENGAGED 60%, PARTNERED 100%,
DECLINED/ARCHIVED 0%) unless the operator overrides the probability on a deal.
Partnered counts as won; Declined and Archived leave the open pipeline. Mixed
currencies are reported per currency and never summed; `weighted_total_cents` is
only present for a single-currency pipeline. The response repeats its
assumptions so a reader can see it is a planning number, not revenue.

### 1.3 Proposal method

`POST /v1/partnership/opportunities/{id}/proposal` renders Markdown from the
recorded summary, the cited evidence with its sources, the recorded overlap,
operator-supplied objectives, scope, timeline and next steps, plus the raise
profile for investor-category records. It refuses with
`not enough recorded data` when the record has neither evidence nor a documented
benefit. Each generation is versioned and audited (`proposal.generated`).

### 1.4 Campaign method

A campaign stores an approach, tone, sender, optional category/stage filter and a
per-run cap (maximum 25). Planning calls the existing `CreateDraft`, so the
renderer, compliance footer, suppression check and length limits are the same
code path as a manual draft. Contacts that are suppressed, already have a draft
awaiting approval, or were already drafted by the campaign are skipped with a
recorded reason. The plan never sends; the existing `Send` gate still requires a
named approver per draft.

---

## 2. API

Added to the existing token-guarded connector (`cmd/isi-connector/businessdev.go`):

```
GET    /v1/partnership/thesis
PUT    /v1/partnership/thesis
POST   /v1/partnership/match
GET    /v1/partnership/deals
PUT    /v1/partnership/deals/{opportunity_id}
DELETE /v1/partnership/deals/{opportunity_id}
GET    /v1/partnership/forecast
GET    /v1/partnership/follow-ups?days=14
GET    /v1/partnership/proposals
POST   /v1/partnership/opportunities/{id}/proposal
GET    /v1/partnership/raise
PUT    /v1/partnership/raise
GET    /v1/partnership/campaigns
POST   /v1/partnership/campaigns
POST   /v1/partnership/campaigns/{id}/plan
```

`ErrInsufficientData` maps to HTTP 422. All other error mapping is unchanged.

The console bridge (`app/api/connect/[...path]/route.ts`) gained a `PUT` export.
It was missing, so the existing `PUT /v1/partnership/accounts/{name}` route was
unreachable from the console; mailbox authorization can now be saved from the UI
as well as from the connector API.

---

## 3. Console

`app/business-development/page.tsx` renders `components/BusinessDevPanel.tsx`:
thesis and scoring, deal editor with forecast table and assumptions, follow-up
and silent-thread lists, proposal composer with Markdown preview, raise profile,
and campaign creation/planning. Linked from the console header and from the
outreach page.

---

## 4. Verification

### 4.1 Automated

`go test -count=1 ./runtime/partnership/` – 24 tests pass (15 from
`partnership-v1` plus 9 new):

| Test | What it holds |
| --- | --- |
| `TestMatchScoresRecordedFieldsAndRequiresThesis` | 70/100 from sector+capability, gaps for missing compatibility/evidence, evidence gate excludes |
| `TestMatchRejectsInvalidWeightsAndLowCompatibility` | weights must sum to 100; threshold exclusions are reported |
| `TestDealValidationAndForecastArithmetic` | negative value, bad currency, probability 101, unknown record rejected; USD/EUR weights 100000/4000000 cents; won stage moves value out of the open pipeline |
| `TestForecastReportsSingleCurrencyTotalAndMissingValue` | single-currency total, zero-value deal counted and reported |
| `TestFollowUpsReportOverdueActionsAndSilentThreads` | 3-day overdue action; 8-day silent thread appears only after the window |
| `TestProposalRefusesInventionAndCarriesEvidence` | 422 without substance; evidence and source quoted; version increments; audit entry written |
| `TestRaiseProfileValidationAndInvestorProposal` | use-of-funds required; investor proposal quotes round, target, instrument |
| `TestCampaignPlanningCreatesPendingDraftsAndSkipsSuppressed` | one draft, one suppressed skip, PENDING_APPROVAL, no duplicate on re-plan, unapproved send refused |
| `TestBusinessLayerStoresEncryptedAndReopens` | thesis/deal/email absent from the on-disk ciphertext; values survive a reopen |

`go vet ./...` clean. `npm run typecheck` clean. `npm run build` emits
`/business-development` and `/partnership`.

### 4.2 Live run (isolated store, fresh key)

Connector rebuilt and started on `127.0.0.1:8611` with
`ISI_PARTNERSHIP_STORE` in a temporary directory, so the demo store from
`partnership-v1` was not touched. Observed:

| Step | Result |
| --- | --- |
| `GET /thesis` before any mandate | `configured:false` |
| `POST /research` with one sourced and one unsourced contact | `dropped_contacts:["Unattributed Person (no source)"]`, one contact kept |
| `POST /opportunities` (Acme, Kestrel, Beta, Empty Corp) | 201 each |
| `POST /suppressions` | 201 |
| `PUT /thesis` | 200, default weights stored |
| `POST /match` with `require_evidence:true` | Acme and Beta excluded with "no cited evidence was recorded"; Kestrel scored 17/100 weak with sector and capability gaps |
| `PUT /deals/{acme}` USD 2,500,000 | currency normalised to USD, probability left to the stage default |
| `GET /forecast` | open value 250000000 cents, weighted 25000000 cents, one overdue next action, 5 assumptions |
| `POST /stage` PARTNERED then back to QUALIFIED | 200; only Acme carried a deal, so the won bucket stayed empty – the module does not invent a value |
| `GET /follow-ups?days=14` | one due action, 1 day overdue, no silent threads |
| `PUT /raise` Seed USD 1,500,000 with use of funds | 200, `configured:true` |
| `POST /opportunities/{kestrel}/proposal` | 201; Markdown contains "Current raise: Seed of USD 1500000 (SAFE)" and the ticket range |
| `POST /opportunities/{empty}/proposal` | 422 `not enough recorded data` |
| `POST /campaigns` then `/plan` | one draft for dana@acme.example, `PENDING_APPROVAL`, one skip "recipient is on the do-not-contact list", campaign `PLANNED` |
| `POST /drafts/{campaign draft}/send` | 409, audited as `draft.send_refused` |
| `GET /audit` | campaign.created, campaign.planned, deal.updated, draft.generated, draft.send_refused, opportunity.accepted ×4, opportunity.stage_changed ×2, proposal.generated, raise.updated, suppression.added, thesis.updated |

Console: `/business-development` and `/partnership` return 200 through the
Next.js bridge, and `/api/connect/partnership/forecast` returns the live
forecast from the connector.

---

## 5. Limits and non-claims

- **No AI backend was connected** during the live run, so research ran in
  `operator-supplied` mode. Matching, forecasting and proposals are correct
  without AI by design; AI refinement of drafts remains unverified against a
  real provider, exactly as recorded in `partnership-and-outreach.md`.
- **The console page was not visually inspected.** It builds, typechecks and
  returns 200; interaction was not clicked through.
- **No real Gmail or Outlook mailbox was used.** The owner's production table is
  unchanged: connect and verify real mailboxes, exercise unsubscribe/bounce
  flows against a real provider, and complete remote history replacement and
  Firebase key revocation.
- **Forecast numbers are only as good as the entered values.** The module
  reports mixed currencies separately and never fills a missing value.
- **A record can be excluded from matching and still receive a campaign draft.**
  Matching applies the thesis; drafting does not claim the thesis was satisfied.
  Campaign planning enforces suppression and duplicate rules only.
- **Deal values are stored in cents as integers** to keep the arithmetic exact;
  the API and console convert to major units.

---

## 6. Successor checkpoint

`autonomous-growth-v1` adds multi-tenant workspaces, negotiation and agreement
records, expected-versus-realized financial tracking, attributed market signals
and a next-best-action queue on top of this layer. It extends the forecasts
reported here (`contracted_cents`, `realized_cents`, `variance_cents`) without
changing the existing fields. See `audit/autonomous-growth.md`.

## 7. Rollback

`partnership-v1` (`97ad953`) remains the verified checkpoint. To return to it:

```bash
git checkout partnership-v1
```

The new store fields are additive and optional, so a database written by this
layer is still read by `partnership-v1` with its existing records intact (the
extra sections are ignored on load). That older code does not know the new
sections, though, so a write through it drops them: roll back by restoring the
file from backup, not by writing through the previous build.
