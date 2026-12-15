# ISI MCP — COS-Cybersecurity

Status: **not connected yet.** This PR adds the governed ISI MCP sidecar
(`isi-mcp/`); Claude/ChatGPT can connect only after it is deployed behind
public HTTPS with real user auth wired (checklist below). Intelligence comes
from the user's own Claude/ChatGPT subscription — **no API keys, passwords,
or cookies** anywhere in this design.

COS-Cybersecurity is a PUBLIC polyglot repo (Next.js app/ + Go/Rust/Android). ISI MCP ships as an isolated sidecar in isi-mcp/ (least invasive: no Next route, no edits to existing files, no build entanglement). Only this template code lands; no secrets or private code are added. Write/exec tools additionally require human approval (not wired yet, so COS denies them fail-closed).

## What was added (additive only, no existing files changed)

- `isi-mcp/src/` — MCP Streamable HTTP core (`POST /mcp`, JSON-RPC 2.0),
  OAuth 2.1 authorization code + PKCE (S256), Client ID Metadata Documents
  with Dynamic Client Registration fallback, RFC 9728 protected-resource
  metadata, refresh-token rotation, tokens stored only as SHA-256 hashes.
- `isi-mcp/adapters/standalone-node.ts` — zero-dependency Node >= 22.6
  sidecar entry point.
- `isi-mcp/test/isi-mcp.test.ts` — acceptance tests (`cd isi-mcp && npm test`).
- `isi-mcp/package.json`, `isi-mcp/README.md`, `isi-mcp/SECURITY.md`, this file.

## Tools and scopes

Scopes: `isi:read`, `isi:write`, `isi:exec`, `isi:admin` (per-user grants,
intersected with requested scopes). Tools: `project.info`,
`files.list/read/write`, `tasks.list/add/complete`, `sandbox.run`
(allowlisted argv, no shell), `tests.run`, `agents.list` (CrewAI/Swarm/
AutoGen roles), `verification.run`, `cos.evaluate` (dry-run),
`audit.list/verify`, `build.status`. File tools are sandboxed to the
project root with path containment; secret-bearing paths (.env, keystores,
.ssh, credentials, *.pem/*.key) are denied and excluded from listings.

## COS governance

Every tool call passes the COS gate before its handler runs, fail-closed:
unknown tool, missing scope, secret path, non-allowlisted/destructive
command, gate error, or missing human approval all deny. Every call
(allow/deny/error) is written to the hash-chained audit log.

For this public repo, `files.write`, `sandbox.run`, and `tests.run` also require a human approval hook; none is wired yet, so COS denies them until the host adds one.

## Run locally (dev only)

```bash
cd isi-mcp && npm test
cd .. && ISI_DEV_USER=you node isi-mcp/adapters/standalone-node.ts
# http://localhost:8787/mcp — ISI_DEV_USER is refused off localhost
```

## Connect Claude / ChatGPT (after deployment)

1. Deploy the sidecar behind public HTTPS; set `ISI_ISSUER` to that origin
   and `ISI_PROJECT_ROOT` to the project directory.
2. Claude: Settings -> Connectors -> Add custom connector ->
   `https://<host>/mcp`. ChatGPT: add a custom MCP server with the same URL.
3. Approve the OAuth sign-in in this app. No key is pasted anywhere.

## Production checklist (still needed before claiming connected)

- [ ] Public HTTPS hostname chosen; `ISI_ISSUER` set to that origin.
- [ ] `resolveUser` wired to real signed-in sessions + per-user scope grants
      (today it returns null outside local dev — authorize fails closed).
- [ ] Consent screen showing client name + requested scopes, approve/deny.
- [ ] OAuth codes/tokens + audit persisted in a DB (in-memory stores are
      per-process and reset on restart; fine for one long-lived sidecar).
- [ ] Rate limiting + request-size limits at the edge.
- [ ] Exec allowlist reviewed for this project; keep it minimal.
