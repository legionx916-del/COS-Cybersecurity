# COS Cognition Runtime (v0.1)

`cos-runtime/` is the governed cognition runtime described in the COS web notes:
ISI is the governance kernel, COS is the execution environment, cognition modes
are executable policy, models are processors, tools are constrained capabilities,
memory is the continuity layer.

**Core rule: models propose. ISI authorizes. Tools execute. Verification confirms.
Memory compresses.**

## Layout

```
cos-runtime/
├── src/
│   ├── app.js                     # Express API: /health, /modes, POST /api/cos, /api/cos/audit
│   ├── kernel/
│   │   ├── isi.js                 # mode loading, policy enforcement, capability mediation
│   │   └── audit.js               # append-only cognition ledger
│   ├── runtime/
│   │   ├── state.js               # immutable CognitionState
│   │   ├── registry.js            # pipeline registry (phase names, per-mode overrides)
│   │   ├── phases/index.js        # shared phases (preprocess, plan, critic, synthesize…)
│   │   ├── verify/                # deterministic AST / pattern verification
│   │   ├── ingestion/             # resolver, indexer, parser, graph builder, filters
│   │   └── sandbox/
│   │       ├── model.js           # model sandbox: local + gated cloud
│   │       ├── tool.js            # tool sandbox: jail, timeout, capability token
│   │       └── workers/           # constrained grep / read child processes
│   ├── adapters/memory.js         # policy-driven compressed memory
│   └── modes/
│       ├── security_audit/        # securityauditlocal_v1
│       ├── research_open/         # researchopenv1
│       └── creative_synthesis/    # creativesynthesisv1
└── workers/python/                # optional companion worker (/completion, /embed, /redact)
```

## Run

```bash
cd cos-runtime
npm install
npm start                    # http://localhost:4010
```

```bash
curl -s localhost:4010/health
curl -s localhost:4010/modes

curl -s -X POST localhost:4010/api/cos \
  -H 'Content-Type: application/json' \
  -d '{"mode":"securityauditlocal_v1","target":{"path":"project"},"constraints":{"maxFiles":200}}'
```

Repositories are audited from inside the jail only: `COS_SANDBOX_ROOT` (default
`sandbox/`), target paths resolve beneath it. `sandbox/project/` is the default
target and is gitignored.

## Cognition modes

A mode is a JSON contract, not a prompt:

- `sandbox_policy` — which sandboxes are mandatory, whether cloud models are allowed
- `execution_policy` — `allow_shell`, `allow_network`, `allow_file_write`
- `memory_policy` — `store_raw_input`, compression strategy
- `verification_policy` — dual verification, local critic, loop caps, improvement threshold
- `pipeline` — ordered phase names, resolved through the pipeline registry

| Mode | Cloud | Tools | Pipeline focus |
|---|---|---|---|
| `securityauditlocal_v1` | no | required | ingest → static pass → local reason → dual verify → risk → memory |
| `researchopenv1` | yes | required | preprocess → plan → research brief → tools → cloud → synthesize |
| `creativesynthesisv1` | yes | not required | preprocess → plan → brief → cloud → synthesize |

Add a mode by creating `src/modes/<name>/mode.json` (plus optional
`policies.json` and `phases.js`); no engine changes are required.

## Security boundaries

- **Capability mediation** — every tool call is authorized by ISI before execution and
  signed with an HMAC capability token.
- **Filesystem jail** — target paths are resolved and prefix-checked against the sandbox
  root in both the parent process and the worker.
- **Child-process isolation** — workers run with a stripped environment, no stdin,
  a hard timeout and an output ceiling; only structured JSON comes back.
- **No raw repo access for models** — ingestion indexes, parses and compresses the
  repository into an artifact graph first. Models receive ranked, redacted slices.
- **Cloud gate** — a mode with `cloud_models_allowed: false` throws before any cloud
  call is attempted.
- **Deterministic verification** — model claims that cannot be backed by AST or pattern
  evidence are rejected as hallucinations and never reach `findings`.
- **Bounded refinement** — `max_refinement_loops` and `improvement_threshold` are part of
  every plan, so loops cannot spiral.

## Environment

| Variable | Default | Purpose |
|---|---|---|
| `COS_RUNTIME_PORT` | `4010` | HTTP port |
| `COS_RUNTIME_ROOT` | repo root | anchor for ledger and sandbox |
| `COS_SANDBOX_ROOT` | `<root>/sandbox` | jail for tool execution |
| `COS_LEDGER_DIR` | `<root>/ledger` | audit + memory JSONL |
| `COS_LOCAL_MODEL_URL` | `http://localhost:8081/completion` | local (Ollama/llama.cpp) model |
| `COS_CLOUD_PROXY_URL` | unset | cloud model proxy; unset means "not configured" |
| `COS_CAPABILITY_SECRET` | per-process random | capability token signing key |
| `COS_MODEL_TIMEOUT_MS` | `30000` | model call timeout |
| `COS_TOOL_TIMEOUT_MS` | `5000` | worker timeout |
| `COS_STATIC_SCAN_MAX` | `40` | grep calls per static pass |
| `COS_PREFETCH_MAX` | `12` | artifacts read for model context |

## API

`POST /api/cos` accepts `{ "mode": string, "input": object }` (or top-level
`target` / `constraints` / `question` / `prompt`). Responses include
`summary`, `findings`, `verification`, `risk`, `graph.stats`, `sliceStats`,
`reasoning`, `cloudReasoning`, `memory`, `audit` and the phase `logs`.

Status codes: `400` missing mode or invalid target, `403` policy violation
(capability, path, cloud gate), `404` unknown mode.

`cos-chat-backend` proxies the same route when `COS_RUNTIME_URL` is set.

## Optional Python worker

```bash
pip install -r cos-runtime/workers/python/requirements.txt
COS_WORKER_PORT=4020 python3 cos-runtime/workers/python/inference_server.py
```

`/completion` proxies a local model, `/embed` returns deterministic hashed
embeddings, `/redact` performs an offline redaction pass.
