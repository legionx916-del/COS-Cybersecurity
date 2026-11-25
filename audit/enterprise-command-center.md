# Enterprise Command Center v1

Status: implemented, built, live-verified in a browser. Tag `enterprise-command-center-v1`.
Platform: **Omnibot Buddy** (application) on **ISI** (infrastructure).

This milestone brings the backend capabilities into one application: individual
sign-in, workspace switching, members and roles, sessions and revocation, the
business-development command center, mailboxes, workspace keys and preservation
status. Nothing from Partnership v1, Business Development v1, Autonomous Growth v1
or Enterprise Identity & Trust v1 was removed; the panels are the same code,
mounted inside the new shell.

## 1. Authentication model

- Sign-in posts to `/api/auth/login`; the connector returns a session token and the
  console stores it in an **httpOnly, SameSite=Lax cookie** (`ob_session`, 12h).
  JavaScript never sees the token.
- `/api/auth/session` resolves the cookie against `GET /v1/auth/me`; expired or
  revoked sessions clear the cookie and send the operator to `/signin`.
- Mutating requests must be same-origin (explicit Origin check on top of SameSite).
- Every console request carries `X-ISI-Console: 1`. The connector refuses to treat
  the shared connector token as an identity for those requests, so **the browser
  cannot fall back to the old shared token**. The token remains a machine
  credential for CLI and automation only.
- `ISI_REQUIRE_SESSION` is intentionally still off. The gate already refuses the
  token for console traffic; the flag is a second, installation-wide switch that
  should only be enabled after an owner has exercised every console operation on
  individual sessions in their own environment.

## 2. What the operator can do

| Screen | Capability |
| --- | --- |
| `/signin` | Sign in; first-run owner creation appears automatically while no account exists |
| `/command-center` | Workspace KPIs (weighted pipeline, contracted, realized, attention), ranked next actions, due follow-ups, relationships, negotiations, market signals, security activity, workspace creation (owner) |
| `/business-development` | Existing BD panel, now inside the shell and following the selected workspace |
| `/partnership` | Existing outreach panel, now workspace-aware |
| `/team` | Members, role changes, removal, invitations with one-time token, account creation (owner), invitation redemption |
| `/connections` | AI connection profiles (existing panel, session-authenticated) |
| `/mailboxes` | Gmail / Outlook / SMTP connection state per workspace, connection test, disconnect |
| `/security` | Own sessions with revocation, identity audit (owner), workspace data-key rotation with typed confirmation and before/after key ids |
| `/preservation` | Read-only checkpoint, store inventory with record counts, snapshot verdicts, rollback commands |
| `/console` | Existing execution console |
| `/` | Redirects to the command center |

The top bar holds one workspace switcher; every panel follows it, and the shell
re-validates the remembered workspace against the signed-in user's memberships so a
previous user's choice cannot leak into the next session.

## 3. New connector surface

```
GET  /v1/auth/status            bootstrap availability and session policy (pre-auth)
POST /v1/auth/login|logout      existing identity routes, now used by the console
GET  /v1/preservation/status    owner-only, read-only: git checkpoint, store counts,
                                snapshots with a live PASS/CHANGED/NO_LIVE_DATA verdict
```

The authorization gate now covers installation routes as well: `/v1/protocols`,
`/v1/exec` and the preservation view require an authenticated caller, while the
workspace-scoped business routes keep per-workspace role checks. `/v1/health`,
`/v1/auth/status`, `/v1/auth/login`, `/v1/auth/bootstrap` and `/v1/auth/logout` are
the only pre-auth paths.

Invitation tokens now use their own `isi_inv_` prefix so they can never be confused
with `isi_ses_` session tokens.

## 4. Verification

Automated:

```
go vet ./...                                  clean
go test ./runtime/... ./cmd/...               green (aiconnect 25, partnership 36,
                                              identity 8, connector 4)
npm run typecheck                             clean
npm run build                                 clean; every page and API route compiles
```

New connector tests assert that console-marked requests without a session get 401
even when `ISI_REQUIRE_SESSION` is off, that a real session works with the header,
that installation routes refuse the shared token, and that `/v1/auth/status` works
before sign-in.

Live browser run (fresh install in `/tmp/ccdata`, connector on 8612, Next dev on
3003, real Chromium against the preview origin):

1. `/command-center` without a session → redirected to `/signin`.
2. Owner sign-in → command center rendered for the default workspace, role owner,
   audit activity visible.
3. Created workspace **Client Alpha**, created account `dana@client-alpha.example`,
   invited her as analyst.
4. Signed out, signed in as Dana, accepted the invitation in the same UI.
5. Dana's shell shows only Client Alpha with role analyst; her requests for the
   default workspace return 403; rotate-key and invite return 403 for her.
6. Signed back in as owner, switched to Client Alpha, rotated its data key:
   `legacy-master-key → e58e7c40f4a3` (the store was empty; the first write mints a
   wrapped data key). Default workspace untouched.
7. Owner sees both workspaces; the audit lists `session.created`,
   `invitation.created`, `invitation.accepted`, `session.revoked`.
8. Fresh network trace of the command center: every request 200, no console errors.

Two defects were found and fixed by that run:

- An empty workspace id during first render produced `/v1/workspaces//...` requests
  and a spurious 403; the shell now renders children only once a concrete
  workspace is selected.
- The selected `?ws=` was overwritten by a `default` fallback before the workspace
  list loaded, and a remembered workspace survived across users. The shell now
  honours `?ws=` first and validates remembered ids against memberships.

## 5. Preserved and unverified

Preserved: every earlier route, store, record, credential, audit entry and CLI
behaviour. The connector token still works from the command line; only browser
traffic is session-only.

Not verified here:
- Real Gmail or Microsoft Graph mailboxes (no authorized accounts); the mailboxes
  screen shows connection state and tests, but no message was sent or received.
- Password change and account recovery screens do not exist yet; an owner creates
  accounts and shares temporary passwords.
- Responsive behaviour on small screens and browsers other than Chromium.
- A full restore from a snapshot onto a clean host; only snapshot/verify/tamper
  detection were exercised.
- Any push to the remote: the local tag is the checkpoint.

## 6. Rollback

```
# code
git checkout enterprise-identity-v1

# data (from a preservation snapshot taken before the change)
./scripts/isi-preserve.sh          # take one now if you have not
cp -a artifacts/preservation/<stamp>/data/. data/
```

The console can be bypassed entirely with the CLI/API on the connector token while
`ISI_REQUIRE_SESSION` stays off, so a UI regression never locks an owner out of the
underlying platform.
