#!/usr/bin/env bash
# Read-only credential scan.
#
# Fails when a credential-shaped string or a previously revoked literal is found
# in tracked working-tree files. Historical matches are advisory only: they are
# expected until the owner performs the history rewrite described in
# audit/preservation-and-security.md.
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

echo "== working tree: previously revoked literals =="
for literal in 'REDACTED_HMAC_KEY_ROTATED_2026_11_25' 'REDACTED_RELEASE_SIGNATURE_ROTATED_2026_11_25'; do
  if git grep -nI -F "$literal" -- . "${excludes[@]}"; then
    echo "FAIL: revoked literal is still present in the working tree"
    status=1
  else
    echo "clean: $literal"
  fi
done

if [ "${1:-}" = "--history" ]; then
  echo "== history (advisory) =="
  remaining=0
  for literal in 'REDACTED_HMAC_KEY_ROTATED_2026_11_25' 'REDACTED_RELEASE_SIGNATURE_ROTATED_2026_11_25'; do
    count=$(git log --all --oneline -S"$literal" | wc -l | tr -d ' ')
    echo "$literal: $count commit(s)"
    if [ "$count" -ne 0 ]; then remaining=1; fi
  done
  if [ "$remaining" -eq 1 ]; then
    echo "NOTE: commits still contain revoked literals. Rotate the credentials and"
    echo "      follow the backed-up rewrite plan in audit/preservation-and-security.md."
  fi
fi

exit $status
