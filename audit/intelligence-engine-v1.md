# Omnibot Buddy Intelligence Engine v1

Date: 2026-11-25
Base checkpoint: `omnibot-assistant-v1` (`31f50a8`)
Status: implemented, tested, browser-verified. Not deployed; nothing was sent,
published or pushed.

## What this milestone adds

`omnibot-assistant-v1` gave the assistant a home, encrypted conversations and a
recorded briefing fallback (`RECORDED BRIEFING · NO MODEL`). This milestone adds
the engine that makes a real model conversation possible: a deterministic plan,
read-only tool execution against workspace records, model selection and fan-out,
and a verification step over the answer before it is stored.

The assistant remains read-only. No tool sends email, edits a record, rotates a
key or manages members.

## Architecture

New package `runtime/intelligence`:

| Piece | Responsibility |
| --- | --- |
| `PlanFor` | Turns the request into an intent (`pipeline`, `relationships`, `outreach`, `negotiations`, `models`, `workspace`), a strategy and an ordered tool list with recorded reasons. Deterministic, no model call. |
| `Registry.Run` | Runs read-only tools with a per-run timeout, records `ok`, latency, facts, items and notes. A failing tool is recorded, never hidden. |
| `RenderEvidence` | Renders the plan and evidence into the model context, and produces the operator-facing evidence chips. |
| `Verify` | Compares numeric claims in the answer against the evidence and flags unsafe action claims ("i sent", "i approved", …). Verdicts: `verified`, `partial`, `unsupported`, `no_figures`, `no_evidence`. |

Assistant runtime (`runtime/assistant`):

1. Persist the user turn (unchanged, still first).
2. Plan the request, honouring an explicit `auto`/`panel`/`chain` strategy.
3. Run the planned tools (15s budget).
4. Prompt the model with `<PLAN>` and `<CONTEXT>` evidence plus the recent
   conversation window.
5. Verify the answer against the evidence, then persist the assistant turn with
   its plan, tool runs and verification.
6. With no model connected, answer from the same tool evidence and label it
   `RECORDED BRIEFING · NO MODEL`.

Connector (`cmd/isi-connector`):

- Eight read-only tools: `workspace.briefing`, `workspace.pipeline`,
  `workspace.next_actions`, `workspace.follow_ups`, `workspace.relationships`,
  `workspace.outreach`, `workspace.negotiations`, `models.health`.
- `panel` fans out to up to three verified profiles in parallel, then makes one
  synthesis call labelled `Synthesized`, falling back to the first successful
  candidate if synthesis fails.
- `chain` uses the engine's existing routing order.
- `GET /v1/workspaces/{ws}/assistant/context` now also returns `tools`,
  `strategies` and `planner`; replies carry `plan`, `tools`, `verification`,
  `panel` and `synthesized`.

UI (`components/Assistant.tsx`):

- Plan and tool catalog in the assistant sidebar.
- Strategy select: `Auto (planner)`, `Panel of 3`, `Chain fallback`.
- Evidence chips: intent, tool count, recorded facts, verification verdict.
- Expandable execution trace: intent, strategy, each tool with facts/items or
  its error, figure support count, unsupported figures, synthesis note.
- Model badge shows the profile/model that answered (`STUB-1` in the live run).

## Verification

Run from the repository root with Go 1.22.12.

| Check | Result |
| --- | --- |
| `gofmt -w runtime/intelligence runtime/assistant cmd/isi-connector` | clean |
| `go vet ./...` | exit 0 |
| `go test ./runtime/... ./cmd/...` | all packages pass |
| `go test ./runtime/intelligence ./runtime/assistant ./cmd/isi-connector -v` | 30 top-level tests pass, 0 fail |
| `npm run typecheck` | exit 0 |
| `npm run build` | exit 0, all routes built |

Tests added by this milestone:

- `runtime/intelligence`: planner intents and strategies, registry ordering,
  failure recording, timeout, render, verification verdicts, unsafe claims.
- `runtime/assistant`: planned tools reach the prompt, reply is persisted with
  its plan/tools/verification, explicit panel strategy is honoured.
- `cmd/isi-connector` (`assistant_engine_test.go`): a real `httptest`
  OpenAI-compatible endpoint registered in a live engine, then
  `SetCredentials → Connect → Verify` and the assistant answering through it:
  - plan + tools + verification, evidence in the prompt, answer returned;
  - an invented figure is recorded `unsupported`;
  - `panel` calls both profiles plus a synthesis call and marks it synthesized;
  - an unverified profile is never selected.

### Live run

Connector on `127.0.0.1:8613` with two local OpenAI-compatible stub profiles
(`local-stub-a`, `local-stub-b`), both `VERIFIED`:

```
health: ready 2 / total 41

auto  → mode answered, profile local-stub-a, model stub-1
        plan {intent: pipeline, strategy: auto,
              tools: [workspace.briefing, workspace.pipeline]}
        tools 2/2 ok (6 facts, 1 fact)
        verification {verdict: verified, figures_checked: 1, figures_supported: 1}
        answer quotes the recorded 0 open deals / no deal values

panel → mode answered, synthesized true, panel [local-stub-a, local-stub-b]
        plan.strategy panel, tools 2/2 ok,
        verification verified (1/1)

chain → mode answered, profile local-stub-a, verification verified
```

Browser (Cloud browser, owner signed in, Default workspace):

- Sidebar shows all eight read-only tools, 2/41 models ready.
- Mode select shows `Auto (planner)` / `Panel of 3` / `Chain fallback`.
- Opening a stored turn shows `EXECUTION · PIPELINE · AUTO · 2/2 TOOLS · VERIFIED`
  and the evidence chips.
- Asking through the UI with `Panel of 3` produced a new turn with
  `EXECUTION · MODELS · PANEL · 2/2 TOOLS · VERIFIED`, chip
  `panel: local-stub-a, local-stub-b`, and the merged answer.

Access checks on the same running connector:

| Probe | Result |
| --- | --- |
| owner asks another workspace | 200 |
| operator (default workspace) asks another workspace | 403 |
| ask after sign-out with the old session | 401 `session_required` |
| console-marked request with only the shared token | 401 (unit test) |

The shared connector token remains a break-glass machine principal by design
(`identity.go`); console requests never fall back to it.

## Limits

- The live model proof uses a local OpenAI-compatible stub, not a vendor
  account. No provider credential was available, so no real vendor endpoint was
  contacted. The stub is a real HTTP endpoint and exercises the same adapter,
  routing, fan-out, synthesis and verification paths a vendor would.
- Planning is deterministic rule matching, not a learned planner. It is
  inspectable and cheap, but it will not decompose novel multi-step tasks.
- Panel size is whatever verified profiles routing selects (two in the live
  run); synthesis is one extra call, not a debate loop.
- Verification is numeric and claim-based: it catches figures absent from the
  evidence and unsafe action claims, not subtle misreadings. `verified` means
  "consistent with recorded evidence", not "true".
- Tools are read-only and workspace-scoped; there is no send, approve, delete,
  rotate or member tool, and no connected third-party application integration.
- No streaming, voice, document/image generation, 3D assistant or autonomous
  task execution in this milestone.
- Conversations still use the 18-message prompt window; there is no summarised
  long-term memory.
- Inserted live test data lives only in `/tmp/omni-assistant-live`; nothing was
  written to the repository data directory.

## Rollback

The previous checkpoint is the tag `omnibot-assistant-v1` (`31f50a8`).
This milestone is additive:

- New: `runtime/intelligence/`, `cmd/isi-connector/assistant_evidence.go`,
  `cmd/isi-connector/assistant_engine_test.go`.
- Modified: `runtime/assistant/assistant.go` (+ tests),
  `cmd/isi-connector/assistant.go`, `components/Assistant.tsx`,
  `cmd/isi-connector/identity_test.go` (harness accepts an engine).

Reverting the milestone commit restores the recorded-briefing-only assistant;
stored conversations remain readable because the new reply fields are optional.

## Preservation

Snapshot taken with the milestone key and data directory:

```
ISI_KEY_FILE=/tmp/omni-assistant-live/master.key \
ISI_DATA_DIR=/tmp/omni-assistant-live \
./scripts/isi-preserve.sh --snapshot
```

See `artifacts/preservation/<stamp>/` for the hashes and record counts.
