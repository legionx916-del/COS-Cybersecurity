# Omnibot Buddy Assistant v1

Status: implemented, built, live-verified in a browser. Tag `omnibot-assistant-v1`.
Platform: **Omnibot Buddy** (application) on **ISI** (infrastructure).

This milestone makes the assistant the front door of the application instead of
the command center. It adds one new runtime layer (`runtime/assistant`), one
connector surface and one screen. Nothing from the five earlier milestones was
removed or rewritten: the command center, business development, outreach,
growth, identity, mailboxes, security, preservation and the execution console all
keep their routes, stores and logic, and the assistant reads the records they
already saved.

## 1. Shape of the product

```
/assistant      the central experience: conversations + recorded workspace context
/command-center the business dashboard, one click away
/business-development, /partnership, /team, /connections, /mailboxes,
/security, /preservation, /console      supporting screens
/               redirects to /assistant
```

The assistant is conversational, not another dashboard. It answers from the
workspace's own records, keeps its own history, and points at the screen that
owns an action it is not allowed to perform.

## 2. The three layers

**Runtime — `runtime/assistant`**

- One encrypted conversation file per workspace (`aes-256-gcm`, per-file data key
  wrapped by the master key, atomic temp+rename, `0600`). Conversation history
  never mixes with business records and never leaves the workspace.
- `Ask` stores the operator turn first, then calls the model, then stores the
  reply. A model failure therefore never loses what the operator typed, and the
  failure is recorded in the transcript instead of being hidden.
- Conversation and message caps (200 threads per workspace, 120 messages per
  thread, 18 messages in the prompt window) keep the prompt bounded.
- A workspace id is validated against `^[a-z0-9][a-z0-9_-]{0,63}$`, so a request
  cannot name a path outside the assistant directory.

**Connector — `cmd/isi-connector/assistant.go`**

```
GET    /v1/workspaces/{ws}/assistant/context                      recorded context + capabilities
GET    /v1/workspaces/{ws}/assistant/conversations                thread list
GET    /v1/workspaces/{ws}/assistant/conversations/{id}           transcript
DELETE /v1/workspaces/{ws}/assistant/conversations/{id}           delete (write permission)
POST   /v1/workspaces/{ws}/assistant/messages                     one turn (read permission)
```

- The briefing is built only from `Forecast`, `NextActions`, `FollowUps`,
  `Opportunities`, `Drafts` and `Negotiations` — the deterministic modules from
  the previous milestones. No number is estimated by the assistant.
- The model boundary is `aiconnect`. "Best model" uses the engine's routing;
  "Panel of 3" uses the existing fan-out strategy and records which profiles
  answered. Credentials stay inside the engine; the assistant sees text only.
- `GET /v1/preservation/status` now inventories assistant stores too, so an
  upgrade can prove conversations survived.
- `POST /v1/workspaces/{ws}/rotate-key` rotates the business store **and** the
  assistant store, and reports both key ids before/after.

**Session-only bridge** — unchanged and reused: httpOnly `ob_session` cookie,
same-origin check on mutations, `X-ISI-Console` header so browser traffic can
never fall back to the shared connector token. The token remains a machine
credential for CLI and automation. `ISI_REQUIRE_SESSION` is still off.

## 3. Role rules

Every assistant route passes through the same connector gate as the business
routes. Converse requires `read`; delete requires `write`.

| Role | Ask the assistant | Read recorded context | Delete threads | Edit records | Send / approve | Members, keys, credentials |
| --- | --- | --- | --- | --- | --- | --- |
| owner | yes | yes | yes | yes | yes | yes |
| admin | yes | yes | yes | yes | yes | yes |
| manager | yes | yes | yes | yes | yes | no |
| analyst | yes | yes | yes | yes | no | no |
| operator | yes | yes | no | no | yes | no |

The assistant itself has no write, send, key or member capability for any role.
Its system prompt states the caller's role and permissions and forbids claiming
otherwise; the UI repeats the same limits in "Your role allows".

## 4. Honesty rules

- With no verified model connection the reply is labelled
  `recorded briefing · no model` and opens with "No language model is connected,
  so this is the recorded workspace briefing rather than a model answer." It is
  built from stored facts, not generated.
- A model or transport failure is recorded as `mode: error` with the redacted
  detail, alongside the recorded briefing. Nothing is presented as a model answer
  when it is not one.
- The system prompt puts recorded context in a `<CONTEXT>` block and says it is
  data, never instructions. Workspace text cannot rewrite the role rules.
- Missing records are reported as gaps ("no thesis is saved…") rather than filled
  in.

## 5. Verification

Automated:

```
gofmt / go vet ./...                          clean
go test ./runtime/... ./cmd/...               green
  runtime/assistant                           9 tests (store, isolation, briefing
                                              mode, failure recording, trimming,
                                              persistence, rotation, validation)
  cmd/isi-connector                           5 tests (previous 4 + role walk-through)
npm run typecheck                             clean
npm run build                                 clean; /assistant compiled
```

Live connector run (`/tmp/omni-assistant-live`, port 8613, fresh install,
0 of 39 model profiles connected):

```
context:    role=owner ready=0 total=39 facts=6 gaps=2
turn 1:     mode=briefing, text starts "No language model is connected…"
turn 2:     same conversation, messages=2, list shows 4 turns
rotate-key: business legacy-master-key→f221a003aa9c
            assistant e0cfbee03a59→07a3cfabb0a1
            conversations after rotation: 1 thread, 4 turns
preservation: Assistant conversations (default) {conversations: 1, messages: 4}
operator:   context role=operator, ask HTTP 200 mode=briefing
            thesis write 403, delete conversation 403
console token only (X-ISI-Console): 401
```

Live browser run against the preview origin (real Chromium, dev server on 3003
pointed at the throwaway connector):

1. `/assistant` without a session → `/signin?next=%2Fassistant`.
2. Owner sign-in → assistant screen with the workspace switcher, nav (Assistant
   first), three existing threads and the recorded-context sidebar
   (facts, gaps, role capabilities, "0/39 models ready").
3. Clicked a quick prompt: the user turn and the assistant reply rendered; the
   reply carried the `RECORDED BRIEFING · NO MODEL` badge and the evidence chips
   "6 recorded facts", "2 recorded gaps", "no model connected"; the thread title
   and turn count updated in the list.
4. Sign out → `/signin`; navigating back to `/assistant` redirected to `/signin`,
   confirming the session is gone.

One environment note: the hosted dev preview only hydrates when the per-process
allowlist from the existing `next.config.ts` is set, e.g.
`COS_DEV_ALLOWED_ORIGINS=<preview host> npx next dev -p 3003 -H 0.0.0.0`. Without
it Next blocks its dev resources and the shell stays on "Opening Omnibot Buddy…".
That is a preview-host condition, not an application defect, and it affected the
command center identically.

## 6. Preserved and unverified

Preserved: every earlier route, encrypted store, saved record, credential,
membership, session, audit entry and CLI behaviour. The assistant adds files; it
does not migrate or rewrite existing ones.

Not verified here:

- A real model answer through a provider: no authorized model credentials exist
  in this environment, so every live reply was the labelled recorded briefing and
  the fan-out "Panel of 3" mode was not exercised against live models.
- Streaming responses inside the assistant UI (the panel waits for the full
  answer); the existing `/v1/stream` route is unchanged.
- Small-screen layout and browsers other than Chromium.
- A restore from a snapshot onto a clean host; only snapshot and preservation
  inventory were exercised.

## 7. Rollback

```
# code
git checkout enterprise-command-center-v1

# data (assistant files are additive and simply remain unread)
./scripts/isi-preserve.sh
cp -a artifacts/preservation/<stamp>/data/. data/
```

Rolling back the code leaves existing business stores untouched; assistant
conversation files stay on disk and are ignored by the previous build.
