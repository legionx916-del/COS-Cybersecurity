#!/usr/bin/env bash
# Read-only credential scan for the working tree, plus an optional history scan.
#
# Working-tree checks fail the build:
#   1. credential-shaped strings in tracked files
#   2. hard-coded credential assignments in the two files that used to carry them
#
# History is clean as of the 2026-11-25 rewrite (see audit/preservation-and-security.md).
# Because the old values must not be written down anywhere, a history lookup for
# them is opt-in: set REVOKED_LITERALS="value1,value2" to scan every commit.
#
# Usage: bash scripts/scan-secrets.sh [--history]
set -uo pipefail

cd "$(dirname "$0")/.." || exit 1

PATTERN='(-----BEGIN [A-Z ]*PRIVATE KEY-----|AIza[0-9A-Za-z_-]{30,}|xox[baprs]-[0-9A-Za-z-]{10,}|gh[pousr]_[A-Za-z0-9]{30,}|sk-(proj-)?[A-Za-z0-9_-]{32,})'
status=0
excludes=(':!scripts/scan-secrets.sh' ':!audit/*.md')

echo "== working tree: credential-shaped strings =="
if git grep -nI -E "$PATTERN" -- . "${excludes[@]}"; then
  echo "FAIL: credential-shaped string found in tracked files"
  status=1
else
  echo "clean"
fi

echo "== working tree: hard-coded credential assignments =="
if git grep -nI -E '(secretKey[[:space:]]*=[[:space:]]*\[\]byte\("|token[[:space:]]*==[[:space:]]*"[A-Za-z])' -- \
  src/ipc ISI-Legion-Workspace; then
  echo "FAIL: a credential is hard-coded instead of read from the environment"
  status=1
else
  echo "clean"
fi

if [ "${1:-}" = "--history" ]; then
  echo "== history: revoked literals =="
  if [ -n "${REVOKED_LITERALS:-}" ]; then
    IFS=',' read -ra literals <<< "$REVOKED_LITERALS"
    for literal in "${literals[@]}"; do
      literal="$(printf '%s' "$literal" | xargs)"
      [ -z "$literal" ] && continue
      count=$(git grep -l -F "$literal" $(git rev-list --all) 2>/dev/null | wc -l | tr -d ' ')
      echo "literal (${#literal} bytes): $count commit(s)"
      if [ "$count" -ne 0 ]; then
        echo "FAIL: a revoked literal is still reachable in history"
        status=1
      fi
    done
  else
    echo "skipped: set REVOKED_LITERALS=\"old-value,other-old-value\" to search every commit"
  fi

  echo "== history: rewrite markers =="
  markers=$(git log --all --oneline -S'REDACTED_HMAC_KEY_ROTATED' | wc -l | tr -d ' ')
  echo "commits carrying the redaction marker: $markers"
fi

exit $status
