#!/usr/bin/env bash
# ISI Preservation & Upgrade Manager.
#
# Runs before and after every upgrade so a change can be judged on evidence:
#   ./scripts/isi-preserve.sh              # inspect, test, snapshot, verify, report
#   ./scripts/isi-preserve.sh --build      # also compile the connector and the console
#   ./scripts/isi-preserve.sh --snapshot   # snapshot only (fast, no tests)
#
# Environment:
#   ISI_KEY_FILE   master key file for record counts (default: data/cos-master.key if present)
#   ISI_DATA_DIR   data directory (default: data)
#   ISI_OUT_DIR    snapshot destination (default: artifacts/preservation/<UTC stamp>)
#   GO_BIN         go binary (default: go)
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

GO_BIN=${GO_BIN:-go}
DATA_DIR=${ISI_DATA_DIR:-data}
STAMP=$(date -u +%Y%m%dT%H%M%SZ)
OUT_DIR=${ISI_OUT_DIR:-artifacts/preservation/$STAMP}
MODE=full
BUILD=0
for arg in "$@"; do
  case "$arg" in
    --snapshot) MODE=snapshot ;;
    --build) BUILD=1 ;;
    --verify-only) MODE=verify ;;
    *) echo "unknown argument: $arg" >&2; exit 2 ;;
  esac
done

KEY_ARGS=()
if [ -n "${ISI_KEY_FILE:-}" ] && [ -f "${ISI_KEY_FILE}" ]; then
  KEY_ARGS=(-key "$ISI_KEY_FILE")
elif [ -f "$DATA_DIR/cos-master.key" ]; then
  KEY_ARGS=(-key "$DATA_DIR/cos-master.key")
else
  echo "note: no master key file found; record counts will be skipped (hashes only)"
fi

mkdir -p "$OUT_DIR"
LOG="$OUT_DIR/run.log"
exec > >(tee -a "$LOG") 2>&1

echo "== ISI Preservation & Upgrade Manager =="
echo "started:  $(date -u +%Y-%m-%dT%H:%M:%SZ)"
echo "root:     $ROOT"
echo "snapshot: $OUT_DIR"
echo

if [ "$MODE" = "full" ] || [ "$MODE" = "verify" ]; then
  echo "--- 1. architecture inspection"
  "$GO_BIN" run ./cmd/isi-preserve inspect -root . -data "$DATA_DIR" ${KEY_ARGS[@]+"${KEY_ARGS[@]}"}
  echo
fi

if [ "$MODE" = "full" ]; then
  echo "--- 2. regression and security tests"
  "$GO_BIN" vet ./runtime/... ./cmd/... 
  "$GO_BIN" test -count=1 ./runtime/... ./cmd/...
  echo
  if [ "$BUILD" = "1" ]; then
    echo "--- 3. builds"
    "$GO_BIN" build -o /dev/null ./cmd/isi-connector
    if [ -f package.json ] && command -v npm >/dev/null 2>&1; then
      npm run typecheck
      npm run build
    fi
    echo
  fi
fi

echo "--- snapshot"
"$GO_BIN" run ./cmd/isi-preserve snapshot -data "$DATA_DIR" -out "$OUT_DIR" ${KEY_ARGS[@]+"${KEY_ARGS[@]}"} -label "pre-upgrade"
echo

echo "--- verification"
"$GO_BIN" run ./cmd/isi-preserve verify -data "$DATA_DIR" -snapshot "$OUT_DIR" ${KEY_ARGS[@]+"${KEY_ARGS[@]}"}
echo

echo "--- repository state"
git rev-parse --short HEAD 2>/dev/null || true
git status --porcelain | head -40 || true
if [ -n "$(git status --porcelain 2>/dev/null)" ]; then
  echo "warning: the working tree has uncommitted changes; a clean tag is the rollback checkpoint"
fi
echo

cat <<'SUMMARY'
--- what this proves, and what it does not
PASS criteria: the test suite (including the identity, cross-workspace and
key-rotation tests) is green, and every file in the snapshot is byte-identical
with no saved record count going backwards.

Not proven here: behavior against a real Gmail or Microsoft mailbox, vendor
API availability, a real second device, or production-host uptime. Those stay
listed as unverified in the audit document until an owner can exercise them.

Rollback: the snapshot holds encrypted byte-for-byte copies under data/ plus
manifest.json (hashes) and report.md. To restore, stop the connector, copy the
snapshot's data files back over data/, restart. The Git tag at HEAD is the code
checkpoint.
SUMMARY
echo
echo "finished: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
