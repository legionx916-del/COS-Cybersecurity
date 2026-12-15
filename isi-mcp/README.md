# ISI MCP sidecar — COS-Cybersecurity

COS-Cybersecurity is a PUBLIC polyglot repo (Next.js app/ + Go/Rust/Android). ISI MCP ships as an isolated sidecar in isi-mcp/ (least invasive: no Next route, no edits to existing files, no build entanglement). Only this template code lands; no secrets or private code are added. Write/exec tools additionally require human approval (not wired yet, so COS denies them fail-closed).

See `../ISI-MCP.md` for connect instructions, scopes, COS policy, and the
production checklist. Quick local check (Node >= 22.6, zero dependencies):

```bash
cd isi-mcp && npm test        # acceptance tests
cd .. && ISI_DEV_USER=you node isi-mcp/adapters/standalone-node.ts
# ISI MCP listening on http://localhost:8787/mcp  (local dev only)
```

`ISI_DEV_USER` is refused on a non-localhost issuer. Production must wire
`resolveUser` to a real signed-in session — until then this endpoint is
honestly **not connected** (authorize fails closed). No API keys, passwords,
or cookies are accepted from MCP clients; OAuth 2.1 + PKCE only.
