# Enterprise Identity & Trust v1

Status: implemented, tested, live-verified. Tag `enterprise-identity-v1`.
Platform identity: **Omnibot Buddy** (application and assistant). **ISI** is the
infrastructure underneath it.

This milestone adds the security foundation the earlier three milestones were
missing: who a caller is, what they may do in which workspace, and how each
tenant's data is keyed and rotated. It is additive. The partnership store format
still opens, the console still works with the connector token, and every earlier
record survives unchanged.

## 1. What shipped

### Identity service (`runtime/identity`)

A separate package so authorization is enforced in one place rather than sprinkled
through the business handlers.

| Concept | Behaviour |
| --- | --- |
| Users | Individual accounts, PBKDF2-HMAC-SHA256 (120k iterations by default), per-user salt, constant-time comparison |
| Roles | `owner`, `admin`, `manager`, `analyst`, `operator` |
| Permissions | `read`, `write`, `send`, `members`, `admin`, mapped per role |
| Sessions | 32-byte random token (`isi_ses_…`), only its SHA-256 is stored, 12h TTL, revocable |
| Lockout | 5 failed logins per address, 5 minute cooldown |
| Invitations | Workspace-scoped, hashed single-use token, expiry, role chosen at invite time |
| Memberships | Per workspace; a user has no access to a workspace they are not a member of |
| Audit | Append-only: bootstrap, login failures, session creation/revocation, invitations, membership changes, role changes, key rotation |
| Storage | AES-256-GCM envelope, own AAD (`cos-isi-identity-store-v1`), mode `0600` |

The last-owner rule is enforced: the final owner of a workspace cannot be demoted
or removed, so a tenant cannot be locked out by accident.

### Authorization gate (connector)

`cmd/isi-connector/identity.go` resolves the caller from `X-ISI-Session` (or
`Authorization: Bearer isi_ses_…`) and then checks the mapped permission for every
`/v1/workspaces/...` and `/v1/partnership/...` route:

- reads → `read`
- mutations → `write`
- sending, approving, credential verification → `send`
- members, invitations, provider accounts, key rotation → `members`/`admin`
- workspace creation → installation owner only
- `/v1/workspaces` listing is filtered to the caller's memberships

The older modules are untouched: the gate wraps them, it does not rewrite them.

### Independent workspace keys and rotation

The partnership store was encrypted directly with the master key. It now uses
envelope encryption:

- every store file gets its own random 32-byte data key;
- the data key is wrapped by the master key (`wrapped_key`, `wrap_nonce`) and never
  written in clear;
- files written before this milestone (no wrapped key) are read with the master key
  and migrated transparently on the next save;
- `POST /v1/workspaces/{ws}/rotate-key` mints a fresh data key and rewrites the file
  atomically (temp file + rename), then drops the cached service so the next read
  opens the rotated file;
- the response reports `key_id_before` / `key_id_after`, short non-secret
  fingerprints, so rotation is observable without exposing key material.

Default workspace and each tenant workspace have different data keys. Rotation of
one tenant does not touch another.

### Endpoints added

```
POST   /v1/auth/bootstrap              first owner (only while no users exist)
POST   /v1/auth/login                  email + password -> session token
POST   /v1/auth/logout
GET    /v1/auth/me                     user, memberships, permissions
GET    /v1/auth/sessions               own sessions, current flagged
DELETE /v1/auth/sessions/{id}          revoke (own, or an admin for another user)
POST   /v1/auth/invitations/accept
GET    /v1/auth/users                  owner/admin
POST   /v1/auth/users
GET    /v1/auth/audit                  owner only

GET    /v1/workspaces/{ws}/members
POST   /v1/workspaces/{ws}/members/invite
PATCH  /v1/workspaces/{ws}/members/{user_id}
DELETE /v1/workspaces/{ws}/members/{user_id}
GET    /v1/workspaces/{ws}/invitations
POST   /v1/workspaces/{ws}/rotate-key
```

Configuration: `ISI_IDENTITY_STORE`, optional first-owner bootstrap from
`ISI_OWNER_EMAIL` / `ISI_OWNER_PASSWORD` / `ISI_OWNER_NAME`, and
`ISI_REQUIRE_SESSION=1` to retire the shared-token path entirely.

## 2. How the three earlier milestones are preserved

| Milestone | What was preserved | Evidence |
| --- | --- | --- |
| Partnership v1 | Outreach, contacts, drafts, approval gate, Gmail/Graph/SMTP adapters, encrypted store | 36 partnership tests green; legacy envelope still opens and migrates on write; `data/partnership.enc.json` untouched |
| Business Development v1 | Thesis matching, deals, forecast, follow-ups, proposals, raise, campaigns | unchanged code paths; scoped routes re-authorized but not rewritten |
| Autonomous Growth v1 | Workspace registry, negotiations, realized revenue, signals, next-best actions | workspace tests green; per-workspace stores and index unchanged on disk; key rotation is per tenant |

Compatibility decisions that keep the old surface alive:

1. **Break-glass token.** `ISI_CONNECTOR_TOKEN` remains the transport credential and
   acts as the legacy principal, so the existing console and scripts keep working.
   `ISI_REQUIRE_SESSION=1` removes that path when an owner is ready.
2. **Legacy envelopes.** A store without `wrapped_key` is read with the master key
   and upgraded on the next write; no migration script, no downtime.
3. **Default workspace.** The pre-existing single-tenant install is workspace
   `default`; existing records and audits are exactly where they were.

## 3. Verification

### Automated

```
go vet ./...                      clean
go test ./runtime/... ./cmd/...   71 tests: aiconnect 25, partnership 36, identity 8, connector 2
npm run typecheck                 clean
npm run build                     clean
```

Identity tests cover: role matrix, last-owner protection, lockout, session expiry
and revocation, invitation single-use and address binding, cross-workspace access
refusal, encrypted-at-rest storage with `0600` mode, and malformed-hash rejection.

Key tests cover: independent data keys per store, legacy migration with records
intact, rotation changing the key without losing records or suppressions, wrong
master key rejected, and per-tenant rotation leaving the default workspace's key
unchanged.

Connector tests (HTTP-level, through the real router) cover: legacy token still
works, unaffiliated user gets 403 on the default workspace, owner-only workspace
creation, invite → accept → tenant read/write, analyst refused `send`, operator
refused `write` but allowed past the gate to send, workspace list filtered to
memberships, immediate rejection after session revocation, and
`ISI_REQUIRE_SESSION` refusing the shared token while leaving profile routes alone.

### Live, isolated install (`/tmp/idlive`, port 8712)

21/21 checks passed: owner bootstrap and login, user creation, analyst blocked from
the default workspace (403), workspace creation, seeded tenant record, invitation
and acceptance, tenant read with the record visible, workspace list filtered,
default workspace still 403 by both paths, key rotation
(`3f6ef1616c15 → bd8a0072443d`) with the record still present, session listing and
revocation, revoked session rejected (401), legacy connector token still accepted,
and the identity audit containing `user.created`, `invitation.created`,
`invitation.accepted`, `membership.granted`, `session.created`, `session.revoked`.

### Preservation manager, live

```
snapshot: 5 files, 2 users, 3 memberships, 2 sessions, 1 suppression, 2 audit entries
verify:   PASS - every snapshotted file is byte-identical, no count went backwards
tamper:   one byte flipped in a copy of identity.enc.json
verify:   FAIL - "content changed since the snapshot", exit 1
```

The tamper case is the important one: verification is not a rubber stamp.

## 4. Preservation & Upgrade Manager

Permanent, additive, and part of the repository from this milestone on.

```
./scripts/isi-preserve.sh               inspect + tests + snapshot + verify + state
./scripts/isi-preserve.sh --build       also compile connector and console
./scripts/isi-preserve.sh --snapshot    snapshot only
GO_BIN=/path/to/go ISI_KEY_FILE=/path/master.key ./scripts/isi-preserve.sh
```

`cmd/isi-preserve` is the engine:

- `inspect` — Git checkpoint, Go package inventory, milestone modules, providers,
  roles, encrypted data files with record counts.
- `snapshot` — copies every data file byte-for-byte, records SHA-256 and size, and
  (with `-key`) decrypts each store read-only to count users, memberships, sessions,
  opportunities, contacts, drafts, accounts, suppressions, audit entries, deals,
  negotiations and signals. Writes `manifest.json` and `report.md`.
- `verify` — re-hashes the live data and fails on any changed or missing file, or on
  any record count moving backwards. New files are reported, not failed.

What it proves: the saved data is byte-identical and the record counts did not
regress, and the test suite (including the security tests) is green.
What it does not prove: vendor behaviour (a real Gmail/Outlook mailbox), a second
physical device, production uptime, or that a human reviewed a specific approval.
Those stay listed below until an owner can exercise them.

Rollback: keep the snapshot directory; stop the connector, copy `snapshot/data/*`
back over the data directory, restart. The Git tag at HEAD is the code checkpoint.
Because snapshots contain encrypted copies of live stores, they live under
`artifacts/preservation/` (ignored) and are mode `0600`.

## 5. Deliberate limits and what stays unverified

- **Console UI.** The identity API is live, but the Next.js console still
  authenticates with the shared connector token and has no sign-in screen, member
  manager or session list. That is the next additive step; until it ships,
  `ISI_REQUIRE_SESSION` should stay off unless the operator uses the API directly.
- **Gmail / Microsoft Graph.** User-authorized mailbox connections, delivery
  verification and response verification still require real accounts and consent.
  The adapters exist; no live mailbox was exercised here.
- **Recovery drills.** The snapshot/verify path is verified; a full restore onto a
  clean host was not performed in this environment.
- **Key custody.** The master key remains an operator-managed file (or
  `ISI_MASTER_KEY`). A managed KMS/HSM is not integrated. Rotating the *master* key
  still requires re-wrapping or re-encrypting stores; per-workspace data keys can be
  rotated individually today.
- **Multi-process deployment.** The connector is a single process with a local file
  store. Horizontal scaling and shared-session storage are out of scope for this
  milestone.
- **Push.** The local repository history was force-pushed once, before the
  credential was revoked, and the remote may still serve the earlier commit. Do not
  assume the remote equals the local tag.

## 6. Next

With identity and tenant keys in place, the next milestone can build the business
communication layer (user-authorized Gmail/Outlook, connection testing and
revocation, approval-controlled delivery with response verification) directly on
these memberships, then the enterprise intelligence layer on top of that. Each of
those upgrades runs through `scripts/isi-preserve.sh` first.
