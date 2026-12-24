#!/usr/bin/env bash
# Tool Fabric end-to-end verification.
#
# Drives the full chain against a running connector:
#   user request -> planner -> fabric -> connector discovery -> scope/permission
#   validation -> prepare -> human approval -> execution -> provider response ->
#   independent verification -> signed receipt
#
# It is read-only against business records and never prints a credential. The
# optional write leg needs a credential the operator is willing to have rejected
# (ISI_WRITE_SECRET); with an invalid credential the provider response is the
# evidence, and nothing is created upstream.
#
# Required environment:
#   ISI_TOKEN      connector transport token (X-ISI-Token)
#   ISI_PASSWORD   password for ISI_EMAIL
# Optional:
#   ISI_BASE             default http://127.0.0.1:8613
#   ISI_EMAIL            default owner@omnibot.example
#   ISI_WORKSPACE        default: first workspace returned for the caller
#   ISI_READ_CONNECTOR   default github-public
#   ISI_WRITE_CONNECTOR  default github-write
#   ISI_WRITE_SECRET     credential to store for the write connector when it has none
#
# Exit codes: 0 all checks passed, 1 a check failed, 2 setup was impossible.
set -uo pipefail

BASE="${ISI_BASE:-http://127.0.0.1:8613}"
TOKEN="${ISI_TOKEN:-}"
EMAIL="${ISI_EMAIL:-owner@omnibot.example}"
PASSWORD="${ISI_PASSWORD:-}"
WORKSPACE="${ISI_WORKSPACE:-}"
READ_CONNECTOR="${ISI_READ_CONNECTOR:-github-public}"
WRITE_CONNECTOR="${ISI_WRITE_CONNECTOR:-github-write}"
WRITE_SECRET="${ISI_WRITE_SECRET:-}"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

FAILURES=0
SESSION=""
HTTP=""
SUMMARY="$TMP/summary.txt"
: >"$SUMMARY"

die() {
  printf 'ERROR: %s\n' "$*" >&2
  exit 2
}

step() { printf '\n== %s ==\n' "$1"; }
note() { printf '  %s\n' "$*"; }

check() { # label, actual, expected
  if [ "$2" = "$3" ]; then
    printf 'PASS  %s = %s\n' "$1" "$2"
  else
    printf 'FAIL  %s = %s (expected %s)\n' "$1" "$2" "$3"
    FAILURES=$((FAILURES + 1))
  fi
}

record() {
  printf '%-34s %s\n' "$1" "$2" >>"$SUMMARY"
}

http() { # method path [body]
  local method="$1" path="$2" body="${3:-}"
  local args=(-sS -X "$method" -H "X-ISI-Token: $TOKEN" -H 'Content-Type: application/json'
    -o "$TMP/resp.json" -w '%{http_code}')
  if [ -n "$SESSION" ]; then
    args+=(-H "X-ISI-Session: $SESSION")
  fi
  if [ -n "$body" ]; then
    args+=(--data "$body")
  fi
  HTTP="$(curl "${args[@]}" "$BASE$path")" || die "request failed: $method $path"
}

field() { jq -r "$1" "$TMP/resp.json" 2>/dev/null; }

has_command() { command -v "$1" >/dev/null 2>&1; }

has_command curl || die "curl is required"
has_command jq || die "jq is required"
[ -n "$TOKEN" ] || die "ISI_TOKEN is required"
[ -n "$PASSWORD" ] || die "ISI_PASSWORD is required"

step "Authentication"
http GET /v1/health
[ "$HTTP" = "200" ] || die "connector is not healthy (HTTP $HTTP)"
http POST /v1/auth/login "$(jq -n --arg email "$EMAIL" --arg password "$PASSWORD" \
  '{email:$email,password:$password,label:"toolfabric-e2e"}')"
[ "$HTTP" = "200" ] || die "login failed (HTTP $HTTP): $(field '.error // "unknown"')"
SESSION="$(field '.token')"
[ -n "$SESSION" ] || die "login returned no session token"
note "signed in as $EMAIL"

if [ -z "$WORKSPACE" ]; then
  http GET /v1/workspaces
  [ "$HTTP" = "200" ] || die "workspace list failed (HTTP $HTTP)"
  WORKSPACE="$(field '.workspaces[0].id // empty')"
fi
[ -n "$WORKSPACE" ] || die "no workspace is available for this caller"
note "workspace $WORKSPACE"

WSP="/v1/workspaces/$WORKSPACE"
FABRIC="$WSP/integrations"

step "Planner routing"
http POST "$WSP/assistant/messages" \
  '{"message":"Which integrations are connected and what needs approval?"}'
if [ "$HTTP" != "200" ]; then
  printf 'FAIL  assistant request returned HTTP %s\n' "$HTTP"
  FAILURES=$((FAILURES + 1))
else
  INTENT="$(field '.result.reply.plan.intent // "missing"')"
  VERDICT="$(field '.result.reply.verification.verdict // "missing"')"
  TOOLS="$(field '[.result.reply.plan.tools[]?] | join(",")')"
  note "intent=$INTENT tools=$TOOLS verdict=$VERDICT"
  check "planner intent" "$INTENT" "integrations"
  if printf '%s' "$TOOLS" | grep -q 'integrations.status'; then
    printf 'PASS  planner consulted integrations.status\n'
  else
    printf 'FAIL  planner did not consult integrations.status\n'
    FAILURES=$((FAILURES + 1))
  fi
  record "planner" "$INTENT/$VERDICT"
fi

step "Connector discovery and negotiation"
http POST "$FABRIC/$READ_CONNECTOR/negotiate"
if [ "$HTTP" != "200" ]; then
  printf 'FAIL  negotiate %s returned HTTP %s: %s\n' "$READ_CONNECTOR" "$HTTP" "$(field '.error // "unknown"')"
  FAILURES=$((FAILURES + 1))
  ACTIVE=false
  CAPABILITIES=""
else
  ACTIVE="$(field '.negotiation.activated')"
  CAPABILITIES="$(field '[.negotiation.capabilities[]?] | join(",")')"
  ADAPTER="$(field '.negotiation.adapter // "missing"')"
  UNSUPPORTED="$(field '[.negotiation.unsupported_actions[]?] | length')"
  note "adapter=$ADAPTER capabilities=$CAPABILITIES unsupported=$UNSUPPORTED"
  check "negotiation activated" "$ACTIVE" "true"
  if printf '%s' "$CAPABILITIES" | grep -q 'repo.get'; then
    printf 'PASS  repo.get was negotiated\n'
  else
    printf 'FAIL  repo.get is missing from the negotiated set\n'
    FAILURES=$((FAILURES + 1))
  fi
  record "negotiated capabilities" "$ACTIVE ($CAPABILITIES)"
fi

step "Prepare (no side effects)"
READ_KEY="e2e-read-$(date +%s)-$RANDOM"
READ_PARAMS='{"owner":"octocat","repo":"Hello-World"}'
http POST "$FABRIC/prepare" "$(jq -n --arg c "$READ_CONNECTOR" \
  '{connector_id:$c,action:"repo.get",params:{owner:"octocat",repo:"Hello-World"}}')"
if [ "$HTTP" != "200" ]; then
  printf 'FAIL  prepare returned HTTP %s: %s\n' "$HTTP" "$(field '.error // "unknown"')"
  FAILURES=$((FAILURES + 1))
  READ_READY=false
  READ_DIGEST=""
else
  READ_READY="$(field '.preview.ready')"
  READ_METHOD="$(field '.preview.method // "missing"')"
  READ_ENDPOINT="$(field '.preview.endpoint // "missing"')"
  READ_DIGEST="$(field '.preview.digest // "missing"')"
  READ_EXECUTED="$(field '.executed')"
  note "$READ_METHOD $READ_ENDPOINT"
  note "digest $READ_DIGEST"
  check "prepare ready" "$READ_READY" "true"
  check "prepare did not execute" "$READ_EXECUTED" "false"
  record "prepared read" "$READ_METHOD $READ_ENDPOINT"
fi

step "Read execution, idempotency and receipt verification"
http POST "$FABRIC/actions" "$(jq -n --arg c "$READ_CONNECTOR" --arg key "$READ_KEY" \
  '{connector_id:$c,action:"repo.get",params:{owner:"octocat",repo:"Hello-World"},idempotency_key:$key}')"
READ_CALL_STATUS="$HTTP"
READ_RECEIPT="$(field '.receipt.id // empty')"
READ_STATUS="$(field '.receipt.status // "missing"')"
READ_PROVIDER_STATUS="$(field '.receipt.http_status // 0')"
READ_EVIDENCE="$(field '[.receipt.evidence[]?] | join("; ")')"
READ_ERROR="$(field '.receipt.error // ""')"
case "$READ_STATUS" in
  SUCCEEDED)
    printf 'PASS  read returned SUCCEEDED (HTTP %s)\n' "$READ_PROVIDER_STATUS"
    ;;
  FAILED | UNKNOWN)
    printf 'WARN  read returned %s (call HTTP %s, provider HTTP %s)\n' \
      "$READ_STATUS" "$READ_CALL_STATUS" "$READ_PROVIDER_STATUS"
    note "provider said: ${READ_ERROR:-no message}"
    ;;
  *)
    printf 'FAIL  read returned no recognised evidence status (%s)\n' "$READ_STATUS"
    FAILURES=$((FAILURES + 1))
    ;;
esac
[ -n "$READ_RECEIPT" ] || { printf 'FAIL  read produced no receipt\n'; FAILURES=$((FAILURES + 1)); }
record "read status" "$READ_STATUS (provider HTTP $READ_PROVIDER_STATUS)"

if [ -n "$READ_RECEIPT" ]; then
  http POST "$FABRIC/actions" "$(jq -n --arg c "$READ_CONNECTOR" --arg key "$READ_KEY" \
    '{connector_id:$c,action:"repo.get",params:{owner:"octocat",repo:"Hello-World"},idempotency_key:$key}')"
  REPLAY_RECEIPT="$(field '.receipt.id // empty')"
  check "idempotent replay returned the same receipt" "$REPLAY_RECEIPT" "$READ_RECEIPT"

  http GET "$FABRIC/receipts/$READ_RECEIPT/verify"
  READ_VERIFIED="$(field '.verified')"
  READ_REASON="$(field '.reason // "missing"')"
  check "read receipt signature" "$READ_VERIFIED" "true"
  note "$READ_REASON"
  record "read receipt signed" "$READ_VERIFIED"
fi

step "Sensitive action: prepare, approve, execute"
http POST "$FABRIC/prepare" "$(jq -n --arg c "$WRITE_CONNECTOR" \
  '{connector_id:$c,action:"issue.create",params:{owner:"octocat",repo:"Hello-World",title:"Tool Fabric end-to-end verification"}}')"
if [ "$HTTP" != "200" ]; then
  printf 'WARN  write connector %s is unavailable (HTTP %s: %s); skipping the approval leg\n' \
    "$WRITE_CONNECTOR" "$HTTP" "$(field '.error // "unknown"')"
  record "approval leg" "SKIPPED (connector unavailable)"
else
  WRITE_READY="$(field '.preview.ready')"
  WRITE_APPROVAL="$(field '.preview.requires_approval')"
  WRITE_BLOCKERS="$(field '[.preview.blockers[]?] | join("; ")')"
  if [ "$WRITE_READY" != "true" ] && printf '%s' "$WRITE_BLOCKERS" | grep -qi "credential"; then
    if [ -n "$WRITE_SECRET" ]; then
      note "storing the supplied credential for $WRITE_CONNECTOR"
      http POST "$FABRIC/$WRITE_CONNECTOR/credentials" "$(jq -n --arg s "$WRITE_SECRET" '{secret:$s}')"
      [ "$HTTP" = "200" ] || die "could not store the write credential (HTTP $HTTP)"
      http POST "$FABRIC/$WRITE_CONNECTOR/negotiate"
      http POST "$FABRIC/prepare" "$(jq -n --arg c "$WRITE_CONNECTOR" \
        '{connector_id:$c,action:"issue.create",params:{owner:"octocat",repo:"Hello-World",title:"Tool Fabric end-to-end verification"}}')"
      WRITE_READY="$(field '.preview.ready')"
      WRITE_APPROVAL="$(field '.preview.requires_approval')"
      WRITE_BLOCKERS="$(field '[.preview.blockers[]?] | join("; ")')"
    fi
  fi
  note "ready=$WRITE_READY approval=$WRITE_APPROVAL${WRITE_BLOCKERS:+ blockers: $WRITE_BLOCKERS}"
  check "write preview ready" "$WRITE_READY" "true"
  check "write preview requires approval" "$WRITE_APPROVAL" "true"
  WRITE_DIGEST="$(field '.preview.digest // "missing"')"
  record "prepared write" "$WRITE_DIGEST"

  if [ "$WRITE_READY" = "true" ]; then
    WRITE_KEY="e2e-write-$(date +%s)-$RANDOM"
    REQUEST_BODY="$(jq -n --arg c "$WRITE_CONNECTOR" --arg key "$WRITE_KEY" \
      '{connector_id:$c,action:"issue.create",params:{owner:"octocat",repo:"Hello-World",title:"Tool Fabric end-to-end verification"},idempotency_key:$key}')"
    http POST "$FABRIC/actions" "$REQUEST_BODY"
    check "requesting a write returns 202" "$HTTP" "202"
    ACTION_ID="$(field '.action.id // empty')"
    PENDING_STATUS="$(field '.action.execution_status // "missing"')"
    check "write awaits approval" "$PENDING_STATUS" "PENDING_APPROVAL"
    record "write requested" "$PENDING_STATUS"

    if [ -n "$ACTION_ID" ]; then
      http POST "$FABRIC/actions/$ACTION_ID/approve"
      check "approve returns 200" "$HTTP" "200"
      APPROVED_BY="$(field '.action.approved_by // "missing"')"
      note "approved by $APPROVED_BY"

      http POST "$FABRIC/actions/$ACTION_ID/execute"
      EXEC_CALL_STATUS="$HTTP"
      EXEC_STATUS="$(field '.receipt.status // "missing"')"
      EXEC_PROVIDER="$(field '.receipt.http_status // 0')"
      EXEC_ERROR="$(field '.receipt.error // ""')"
      case "$EXEC_STATUS" in
        SUCCEEDED | FAILED | UNKNOWN | REJECTED)
          printf 'PASS  execution recorded %s (call HTTP %s, provider HTTP %s)\n' \
            "$EXEC_STATUS" "$EXEC_CALL_STATUS" "$EXEC_PROVIDER"
          ;;
        *)
          printf 'FAIL  execution recorded no evidence status (%s)\n' "$EXEC_STATUS"
          FAILURES=$((FAILURES + 1))
          ;;
      esac
      [ -n "$EXEC_ERROR" ] && note "provider said: $EXEC_ERROR"
      if [ "$EXEC_STATUS" = "FAILED" ] && [ "$EXEC_PROVIDER" -ge 400 ] 2>/dev/null; then
        note "the provider rejected the credential, as intended for a verification run"
      fi
      record "write executed" "$EXEC_STATUS (provider HTTP $EXEC_PROVIDER)"

      EXEC_RECEIPT="$(field '.receipt.id // empty')"
      if [ -n "$EXEC_RECEIPT" ]; then
        http GET "$FABRIC/receipts/$EXEC_RECEIPT/verify"
        check "write receipt signature" "$(field '.verified')" "true"
        note "$(field '.reason // "missing"')"
        record "write receipt signed" "$(field '.verified')"
      else
        printf 'FAIL  executed action produced no receipt\n'
        FAILURES=$((FAILURES + 1))
      fi
    fi

    step "Sensitive action: rejection"
    http POST "$FABRIC/actions" "$(jq -n --arg c "$WRITE_CONNECTOR" --arg key "e2e-reject-$(date +%s)-$RANDOM" \
      '{connector_id:$c,action:"issue.create",params:{owner:"octocat",repo:"Hello-World",title:"Tool Fabric rejection check"},idempotency_key:$key}')"
    check "rejection candidate awaits approval" "$HTTP" "202"
    REJECT_ID="$(field '.action.id // empty')"
    if [ -n "$REJECT_ID" ]; then
      http POST "$FABRIC/actions/$REJECT_ID/reject"
      check "reject returns 200" "$HTTP" "200"
      check "rejected action is REJECTED" "$(field '.action.execution_status // "missing"')" "REJECTED"
      record "write rejected" "REJECTED"
    fi
  fi
fi

step "Summary"
cat "$SUMMARY"
printf '\n'
if [ "$FAILURES" -ne 0 ]; then
  printf 'RESULT: %d check(s) failed\n' "$FAILURES"
  exit 1
fi
printf 'RESULT: all structural checks passed; provider outcomes are recorded above as they happened\n'
