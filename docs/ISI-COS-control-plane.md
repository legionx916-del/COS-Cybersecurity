# ISI / COS control plane — implementation status

This document maps the consolidated ISI/COS architecture onto the code in this repository after the
control-plane upgrade. Nothing that existed before was removed: the nine-layer constitutional
runtime (`lib/cos/legion.ts`, `lib/cos/engine.ts`, `lib/cos/constitution.ts`, `lib/cos/memory.ts`),
the Trinity orchestrator (`lib/trinity/*`), the Legion tesseract (`legion_runtime/`, `app/tesseract`)
and the launcher APK are unchanged except for additive exports and imports.

## New modules (`lib/cos/`)

| Module | Implements | Notes |
| --- | --- | --- |
| `canonical.ts` | Deterministic canonical JSON (RFC 8785 style) and SHA-256 digests | Throws on values JSON cannot represent, so callers fail closed. |
| `keys.ts` | ML-DSA-65 and Ed25519 key pairs in the state directory | Private keys are written `0600` and never returned over HTTP. |
| `state-store.ts` | Durable SQLite control state (`node:sqlite`, WAL, `synchronous=FULL`) | Approval consumption, revocation, payments, operation journal, uploads. |
| `classification.ts` | PUBLIC → CRITICAL classification and routing permissions | A claim can raise a level, never lower it. |
| `schema.ts` | Strict JSON Schema validator for tool arguments | Unknown properties are rejected unless the schema allows them. |
| `policy.ts` | Deterministic policy document, role allowlist, dual-control verbs, execution profiles, approval quorum, policy hash | Single policy authority for tools and routing. |
| `capabilities.ts` | ML-DSA-65 capability tokens (`iss`, `sub`, `role`, `aud`, `session_id`, `capabilities`, `iat`, `exp`, `jti`, `policy_version`, `policy_hash`, `framework`) | Verifies signature, issuer kid, audience, role, subject, operation, session, expiry, revocation and policy match. |
| `approvals.ts` | Ed25519 signed human approvals | Bound to tool name, canonical payload digest, policy version; distinct-human quorum; single-use consumption in one transaction. |
| `audit.ts` | Hash-chained receipts with ML-DSA-65 signature, durable append, signed checkpoints and independent verification | `H_n = SHA-256(canonical(R_n minus entry_hash/signature) || H_(n-1))`, genesis 64 zeros. |
| `egress.ts` | Outbound allowlist and fail-closed redaction | Structured walk, Unicode NFKC normalisation, secret patterns, entropy detection, encoded payload probe, credential fields, post-redaction verification. |
| `tools.ts` | Frozen trusted tool registry with schemas and profiles | Real local tools: telemetry summary, digest inspection, golden hashes, code validation (parse only), isolated test run (Node `vm`), audit chain verify and note, token revocation, approved-source corpus search. |
| `broker.ts` | `cosExecuteTool` pipeline and `CircuitBreakers` / `RateLimiter` | Never accepts an executor function. Writes the authorization receipt before dispatch or approval consumption. |
| `inference-router.ts` | Unified model router gate for CrewAI, AutoGen, Swarm and direct agents | Refuses router bypass, enforces classification/egress/redaction, local fallback only for provider outage. |
| `financial.ts` | Payment preparation, submission, `outcome_unknown`, reconciliation by idempotency key | No default provider; no blind retry; no hard-coded credentials. |
| `recovery.ts` | HEALTHY/DEGRADED/OFFLINE/QUARANTINED/RECOVERY/LOCKDOWN states, operation journal, restart recovery | Leaving LOCKDOWN needs a verified chain and a human authorisation. |
| `threat.ts` | Prompt injection scanning, model artifact verification, supply-chain upload gate | Upload lifecycle `QUARANTINE → AWAITING_APPROVAL → APPROVE → RELEASE`; a new version never inherits approval; version substitution is refused. |
| `handoff.ts` | Inter-agent handoff envelope and validation | Digest binding, session binding, capability subset check, replay protection, expiry. |
| `control-plane.ts` | Composition of all authorities over one state directory | Used as a process singleton and as fresh instances by the matrix. |
| `security-matrix.ts` | Adversarial matrix T001–T025 plus R01–R04 | Runs against a temporary state directory with real keys, store and audit log. |

## Orchestration integration

`lib/trinity/governed.ts` issues each framework an agent identity (`crewai-planner-01`,
`autogen-analyst-01`, `swarm-researcher-01`) and routes the task through the same router gate before
calling the existing orchestrator. `lib/trinity/orchestrator.ts` only gained an `export` on
`choosePattern`; its behaviour is unchanged. The existing `/api/trinity` route is unchanged.

## API surface (additive)

| Route | Purpose |
| --- | --- |
| `GET/POST /api/cos/control` | Control-plane status; operations: `audit_checkpoint`, `recover_after_restart`, `move_recovery`, `trip_breaker`, `reset_breaker`, `revoke_approval`. |
| `POST /api/cos/broker` | `cosExecuteTool`. The console can issue a short-lived capability and sign console-operator approvals; external callers can supply their own signed tokens. |
| `GET/POST /api/cos/audit` | Chain verification and signed checkpoints. |
| `GET/POST /api/cos/security` | Run the T001–T025 + R01 matrix on a fresh temporary control plane. |
| `GET/POST /api/router` | Router status (with a loopback probe of Ollama) and authorisation decisions; `mode: "run"` performs a governed Trinity run. |
| `/cos/control` | Control-plane page in the site navigation (item 06). |

## Independent verifier

```bash
node scripts/isi-cos-audit-verify.mjs \
  --input .legion-state/isi-cos/audit/receipts.log \
  --public-key .legion-state/isi-cos/audit-signing.pub.pem \
  --checkpoints .legion-state/isi-cos/audit/checkpoints.log \
  --strict
```

The script uses only `node:crypto` and filesystem reads. It detects missing, duplicate, reordered and
modified entries, broken hash links, invalid signatures, inconsistent timestamps, unknown policy
versions, unexpected policy transitions and checkpoint mismatches.

## Adversarial matrix result (local, 2026-12-24)

`POST /api/cos/security` → 29 of 29 rows passed, audit chain verified. Rows T001–T025 map
one-to-one to the specification's table; R01 proves CrewAI, AutoGen and Swarm each obtain a decision
from the same router gate; R02 covers redaction and egress; R03 covers the upload gate; R04 covers
handoff replay and privilege escalation.

## Honest boundaries

- **Hardware broker not connected.** `isolate_network_link`, `release_wire`, `ot_breaker_command`,
  `modify_firmware` and `delete_protected_data` are governed by policy and approvals, then denied with
  `HARDWARE_BROKER_UNAVAILABLE`. Approval tokens are not consumed when the broker is absent.
- **Payment broker not connected.** `FinancialLedger` has no default provider and refuses to submit.
  The `outcome_unknown` and reconciliation logic is real and is exercised by T023 with an injected
  provider inside the test harness only.
- **Online provider calls are not made by this process.** The router gate authorises the route,
  applies redaction and checks the allowlist; the actual provider request needs configured
  credentials and is the deployment's job. No fake provider traffic exists.
- **Isolated test sandbox is a Node `vm` isolate**, not an OS container or microVM. It blocks code
  generation, has no host handles and enforces a 500 ms timeout; true kernel-level isolation still
  needs namespaces/seccomp/cgroups or a microVM on the host.
- **Operator keys are software keys** in the state directory (0600). Hardware-backed signing
  (TPM/YubiKey) is not wired.
- **Router and control plane are Node-only** because they use `node:crypto` ML-DSA-65 and
  `node:sqlite`. They do not run on Cloudflare Workers, same as the existing `/api/cos` route.
- **Supply-chain upload gate and handoff validation** are implemented and covered by matrix rows
  R03 and R04; neither has a dedicated public API route.
- **Multi-process concurrency** is proven across two SQLite connections in one process (T012); a
  multi-host deployment still needs a shared transactional database.
- The router is the in-app gate at `/api/router`; the separate listener at `127.0.0.1:8080/v1`
  described in the specification is not started as its own daemon.
- WESM and CSR remain as described on the COS page: specified, pending their expansion.
