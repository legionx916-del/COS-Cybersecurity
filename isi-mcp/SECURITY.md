# ISI MCP Security Checklist

## Design rules (non-negotiable)
- [ ] No API keys, passwords, or cookies accepted from MCP clients, ever.
      OAuth 2.1 authorization code + PKCE S256 is the only way in.
- [ ] Private repos stay private. The MCP server exposes governed tools,
      not source dumps; secret-bearing paths (.env, keystores, .ssh,
      credentials, local.properties, *.pem/*.key) are denied by COS and
      excluded from listings.
- [ ] COS gate is fail-closed: unknown tool, missing scope, gate error,
      or missing human approval all deny. Handlers never run first.
- [ ] Exec is argv-only (no shell), allowlisted per project, cwd pinned
      to the project sandbox, time- and output-capped.
- [ ] Every call (allow, deny, error) is written to the hash-chained audit
      log with user + client identity.

## Before deploying a project
- [ ] `resolveUser` returns real users/scopes; default-deny verified.
- [ ] `ISI_DEV_USER` unset in production (server also refuses it remotely).
- [ ] Consent screen shows client + scopes; user can revoke grants.
- [ ] Tokens/codes persisted server-side as hashes; refresh rotation on.
- [ ] HTTPS only; HSTS at the edge; redirect URIs exact-matched.
- [ ] CIMD documents fetched over HTTPS, `client_id` in the document must
      equal the URL it was fetched from (enforced in template).
- [ ] Rate limits on /oauth/* and /mcp; body size caps.
- [ ] Approval hook wired for write/exec tools if the project wants
      human-in-the-loop (policy.approvalRequiredTools).
- [ ] Repo hygiene: no committed .env / keystores / .ssh material in the
      project being exposed (see REPO-INVENTORY.md flags — rotate anything
      that was ever committed).

## Known limits of this template
- In-memory OAuth/audit stores (persist for serverless; audit file option
  exists for single-process hosts).
- No server-initiated SSE stream (GET /mcp = 405, spec-allowed); tools are
  request/response only.
- Consent UI is the host app's job.
