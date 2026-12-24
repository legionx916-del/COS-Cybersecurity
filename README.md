# Legion COS — COS-Cybersecurity

Deterministic cyber-physical control plane with a bounded AI inference surface.
**Core invariant: the LLM explains; it does not define.**

Four planes, four languages, one contract:

| Plane | Language | Location | Responsibility |
|---|---|---|---|
| Ingestion / normalisation | Go | `ontology/`, `src/gateway/`, `src/analytics/` | Canonical entities, rate limiting, payload threat scoring |
| Admission / immutability | Go + Rust | `src/wal/`, `quantum/` | Monotonic sequence, hash-chained WAL, mesh latency guard |
| Interpretation | Python | `app/`, `inference/` | Semantic firewall, reasoning packets, ISI debate + synthesis |
| Actuation safety | Go + Python | `src/pfvs/`, `inference/pfvs_kernel.py` | Playbook verification before any action runs |

## Web version

- **Next.js console** — `app/page.tsx`, `components/TerminalConsole.tsx`, `app/api/stream/route.ts`
  (quantum bridge over the local unix socket).
- **React + Express chat** — `cos-web-chat/` (Vite) and `cos-chat-backend/` (Express), proxied to the
  Python ISI service.

```bash
# Chat backend
cd cos-chat-backend && npm install && npm start
# Chat frontend
cd cos-web-chat && npm install && npm run dev   # http://localhost:5173
```

## COS cognition runtime (v0.1)

`cos-runtime/` is the governed cognition runtime: ISI kernel, immutable
CognitionState, capability-mediated dual sandbox, repository ingestion and three
cognition modes (`securityauditlocal_v1`, `researchopenv1`, `creativesynthesisv1`).

```bash
cd cos-runtime && npm install && npm start   # http://localhost:4010
curl -s -X POST localhost:4010/api/cos -H 'Content-Type: application/json' \
  -d '{"mode":"securityauditlocal_v1","target":{"path":"project"}}'
```

`cos-chat-backend` exposes the same route when `COS_RUNTIME_URL` is set.

## Python ISI service

```bash
pip install flask requests cryptography
./setup_keys_auth.sh          # prints the /setkey admin token
./setup_keys.sh               # stores provider keys encrypted in keyvault/
cd app && python3 server.py   # http://localhost:8080
```

Optional offline inference: `./setup_local_ai.sh` (llama.cpp on port 8081).

## Android version

`android/` is a Jetpack Compose launcher (`com.isi.legion.launcher`) with
`ChatDashboard.kt` and `GoOrchestratorClient.kt`, plus the manifest, activity and theme.

```bash
cd android && ./gradlew assembleDebug
```

The client defaults to `http://127.0.0.1:8501/evaluate`.

## Go services

```bash
cd src && go run .        # analytics gateway on :8082 (/evaluate, /health)
go build ./...            # root module: cmd/, core/, mesh/, ontology/, runtime/, src? (own module)
```

## Rust workspace

```bash
cd quantum && cargo test --workspace
```

## Docs

- [`docs/LEGION_COS_SPEC.md`](docs/LEGION_COS_SPEC.md) — sections 1–6, control-loop matrix.
- [`docs/ISI_ARCHITECTURE.md`](docs/ISI_ARCHITECTURE.md) — consensus, trust calibration, trinity.
- [`docs/PYTHON_APP.md`](docs/PYTHON_APP.md) — Python service layout, endpoints, env vars.
- [`docs/COGNITION_RUNTIME.md`](docs/COGNITION_RUNTIME.md) — ISI kernel, cognition modes, sandboxes, API.

## Security notes

- The Go encryption plane (`src/encryption/`) encrypts data with AES-256-GCM. It reads the key from the `KEY_GITHUB_PUSH` environment variable; never commit that value.
- Provider keys are AES-256-GCM encrypted at rest (`keyvault/`); never commit them.
- `/setkey` requires the admin token in `keyvault/.admin_token` (`Authorization: Bearer …`).
- Every firewall check, block and quorum flag is appended to `ledger/trace.log`.
