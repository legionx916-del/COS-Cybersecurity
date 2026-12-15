/** ISI MCP sidecar for COS-Cybersecurity (Batch 1 rollout). Run from repo root:
 *    ISI_DEV_USER=you node isi-mcp/adapters/standalone-node.ts   (local only)
 *  Production: public HTTPS + ISI_ISSUER + real resolveUser (see ISI-MCP.md).
 *  No API keys/passwords/cookies; OAuth 2.1 only. Not connected until deployed. */
/** Standalone Node adapter: `node adapters/standalone-node.ts`
 *  Env: ISI_ISSUER (public origin), ISI_PROJECT_ROOT, ISI_PROJECT_NAME, PORT.
 *  ISI_DEV_USER is for LOCAL DEVELOPMENT ONLY: it makes resolveUser return
 *  that user with all scopes. In production, wire resolveUser to your app's
 *  real signed-in session. Never set ISI_DEV_USER on a public deployment. */
import { createServer } from "node:http";
import { IsiMcpServer } from "../src/server.ts";
import type { Scope } from "../src/types.ts";

const port = Number(process.env["PORT"] ?? 8787);
const issuer = process.env["ISI_ISSUER"] ?? `http://localhost:${port}`;
const devUser = process.env["ISI_DEV_USER"];
if (devUser && !issuer.includes("localhost")) {
  console.error("REFUSING TO START: ISI_DEV_USER set with a non-localhost issuer.");
  process.exit(1);
}
const server = new IsiMcpServer({
  issuer,
  projectRoot: process.env["ISI_PROJECT_ROOT"] ?? process.cwd(),
  projectName: process.env["ISI_PROJECT_NAME"] ?? "cos-cybersecurity",
  auditFile: process.env["ISI_AUDIT_FILE"] ?? null,
  allowLocalhostCimd: process.env["ISI_ALLOW_LOCALHOST_CIMD"] === "1",
  // Public repo: write/exec need a human approval hook; none is wired
  // yet, so COS denies them fail-closed until the host adds one.
  policy: { execAllowlist: [["node", "--version"], ["node", "--test"]], approvalRequiredTools: ["files.write", "sandbox.run", "tests.run"] },
  testArgv: ["node", "--test", "isi-mcp/test/isi-mcp.test.ts"],
  resolveUser: () => devUser
    ? { userId: devUser, scopes: ["isi:read", "isi:write", "isi:exec", "isi:admin"] as Scope[] }
    : null,
});
const MAX_BODY = 1_048_576;
createServer(async (req, res) => {
  try {
    const chunks: Buffer[] = [];
    let total = 0;
    for await (const c of req) {
      total += (c as Buffer).length;
      if (total > MAX_BODY) {
        res.writeHead(413, { "content-type": "application/json" });
        res.end(JSON.stringify({ error: "request_too_large" }));
        req.destroy();
        return;
      }
      chunks.push(c as Buffer);
    }
    const headers: Record<string, string> = {};
    for (const [k, v] of Object.entries(req.headers)) if (typeof v === "string") headers[k.toLowerCase()] = v;
    const out = await server.handle({ method: req.method ?? "GET", url: req.url ?? "/", headers, body: Buffer.concat(chunks).toString("utf8") });
    if (!res.writableEnded) { res.writeHead(out.status, out.headers); res.end(out.body); }
  } catch {
    try {
      if (!res.headersSent && !res.writableEnded) {
        res.writeHead(400, { "content-type": "application/json" });
        res.end(JSON.stringify({ error: "bad_request" }));
      } else if (!res.writableEnded) res.end();
    } catch { /* socket already gone */ }
  }
}).listen(port, () => console.log(`ISI MCP (${server.cfg.projectName}) listening on ${issuer}/mcp`));
