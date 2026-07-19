# COS-QVM v0.4.0 — Quantum ARM Runtime

Everything from the design conversation, consolidated into one workspace,
in one version. v0.4.0 reinstates the two crates that were deferred at
the v0.2.0/v0.3.0 freeze (`cos-estimator`, `cos-inventory`) so nothing
from the transcript is left out.

## One-time setup

```bash
bash bootstrap.sh
```

That's it. The script installs Rust if it isn't already present (Termux
`pkg install rust`, or points you to rustup otherwise), writes the full
workspace to `./quantum`, generates a lockfile, formats, lints, tests,
builds the release binary, and runs a demo Bell-state simulation so you
can see it working — all in one pass. Nothing else to run afterward
unless you're iterating on the code.

If you already have the `quantum/` directory (e.g. from unzip) just run
`./quantum/verify.sh` instead — `bootstrap.sh` is for going from nothing
to a built binary in one shot, `verify.sh` is the CI gate on its own.

## Architecture

```
cos-cli  (binary: cos-qvm)
  |-- cos-ir          canonical schema, IR, validation, version source of truth
  |-- cos-statevector deterministic exact-statevector simulator, memory-bounded
  |-- cos-policy      PQC "Harvest Now, Decrypt Later" exposure risk scoring
  |-- cos-runtime     ARM/NEON + RAM hardware capability discovery
  |-- cos-estimator   Data Protection Window: when does HNDL risk become real
  '-- cos-inventory   per-algorithm PQC risk/migration matrix, raw asset scan
```

## Commands

```bash
cos-qvm --version
cos-qvm quantum bell --qubits 2 --shots 1000 --seed 1337
cos-qvm quantum simulation payload.json [--shots N] [--seed S]
cos-qvm security scan asset.json          # cos-policy: weighted exposure score
cos-qvm inventory scan inventory.json     # cos-inventory: per-algorithm breakdown
cos-qvm estimator window --start 2026 --years 30 --threat-year 2040
cos-qvm hardware profile
```

`security scan` and `inventory scan` answer related but different
questions and take different JSON shapes on purpose:

- **`security scan`** (`cos-policy`) takes a full `QuantumIR` envelope
  with a `security_context` (classification, retention, exposure, key
  age) and produces one weighted 0-100 risk score.
- **`inventory scan`** (`cos-inventory`) takes a flat `AssetInventory`
  (just `asset_id`, `host`, `detected_algorithms`) and produces a
  per-algorithm breakdown with concrete PQC migration targets (e.g.
  "RSA-2048 -> ML-KEM-1024 / LMS").

Example `inventory.json`:

```json
{
  "asset_id": "vpn-gateway-01",
  "host": "10.0.0.5",
  "detected_algorithms": ["AES-256", "RSA-2048"]
}
```

Example `estimator window` output tells you whether an asset's
required-confidentiality period outlives the estimated arrival of a
cryptanalytically relevant quantum computer, i.e. whether data harvested
today would still be worth decrypting later.

## What changed from v0.3.0

Only additive changes -- nothing in `cos-ir`, `cos-statevector`,
`cos-policy`, `cos-runtime`, or `cos-cli`'s existing `security`/`quantum`/
`hardware` subcommands was touched. `cos-estimator` and `cos-inventory`
are new workspace members with their own dependency edges into `cos-cli`
only; no crate depends on either of them, so the v0.3.0 dependency graph
is unchanged and this is a strictly additive freeze.

## Known integration point (not wired here)

The earlier Go orchestrator / IPC-bridge design (cmd/cos main.go talking
to a Python telemetry engine) predates this Rust consolidation and was
superseded by it -- `cos-cli` is the entrypoint. If Go still needs to
call into this, shell out to `cos-qvm` as a subprocess and parse its JSON
stdout (the `TelemetryEnvelope<T>` shape is stable and versioned via
`cos_version`), rather than reviving the old Unix-socket IPC to Python.
