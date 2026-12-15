import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash, randomBytes } from "node:crypto";
import {
  appendFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync,
  symlinkSync, truncateSync, writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { execFileSync } from "node:child_process";
import { AuditLog } from "../src/audit.ts";
import { cosEvaluate, DEFAULT_POLICY } from "../src/cos.ts";
import { isAllowedRedirectUri, isPrivateIp, OAuthServer } from "../src/oauth.ts";
import { isSecretPath, listFiles, readFile, resolveInSandbox, writeFile } from "../src/sandbox.ts";
import { IsiMcpServer } from "../src/server.ts";
import { runArgv } from "../src/tools.ts";
import type { Principal } from "../src/types.ts";

const principal: Principal = { userId: "michael", clientId: "c", scopes: ["isi:read", "isi:write", "isi:exec", "isi:admin"] };
const tmp = (): string => mkdtempSync(join(tmpdir(), "isi-sec-"));
const entry = { userId: "michael", clientId: "c", action: "tool:x", target: "p", decision: "allow" as const, detail: "ok" };

test("audit: missing trailing newline does not concatenate JSON lines", () => {
  const file = join(tmp(), "audit.log");
  const a = new AuditLog(file);
  a.record(entry);
  truncateSync(file, readFileSync(file).length - 1); // strip final \n
  const b = new AuditLog(file);
  b.record(entry);
  const lines = readFileSync(file, "utf8").trim().split("\n");
  assert.equal(lines.length, 2);
  lines.forEach((l) => JSON.parse(l));
  assert.equal(new AuditLog(file).verify().ok, true);
});

test("audit: failed append leaves no phantom entry and next chain is intact", () => {
  const dir = tmp();
  const file = join(dir, "sub", "audit.log");
  const log = new AuditLog(file);
  log.record(entry);
  // Make the parent a file so mkdir/append fails.
  const bad = new AuditLog(join(dir, "blocker", "audit.log"));
  writeFileSync(join(dir, "blocker"), "x");
  assert.throws(() => bad.record(entry));
  assert.equal(bad.entries.length, 0);
  assert.equal(bad.verify().ok, true);
});

test("audit: verify re-reads file and detects truncation/deletion/edit", () => {
  const file = join(tmp(), "audit.log");
  const log = new AuditLog(file);
  log.record(entry); log.record(entry);
  assert.equal(log.verify().ok, true);
  appendFileSync(file, "");
  const lines = readFileSync(file, "utf8").trim().split("\n");
  writeFileSync(file, lines[0] + "\n"); // truncate history
  assert.equal(log.verify().ok, false);
  writeFileSync(file, lines.join("\n").replace('"ok"', '"rewritten"') + "\n");
  assert.equal(log.verify().ok, false);
});

test("cos: exec allowlist is exact argv, node --test --import is denied", () => {
  const run = (argv: string[]) => cosEvaluate(DEFAULT_POLICY, principal, "sandbox.run", "isi:exec", { argv });
  assert.equal(run(["node", "--test"]).allow, true);
  assert.equal(run(["node", "--test", "--import=./evil.mjs"]).allow, false);
  assert.equal(run(["node", "--version", "extra"]).allow, false);
  assert.equal(run(["npm", "test", "--", "x"]).allow, false);
});

test("cos: approval-required dry run reports pending, never unconditional allow", () => {
  const policy = { ...DEFAULT_POLICY, approvalRequiredTools: ["files.write"] };
  const dry = cosEvaluate(policy, principal, "files.write", "isi:write", { path: "x.txt" }, { dryRun: true, approvalHookConfigured: false });
  assert.equal(dry.allow, false); assert.equal(dry.pending, true);
  const dryHook = cosEvaluate(policy, principal, "files.write", "isi:write", { path: "x.txt" }, { dryRun: true, approvalHookConfigured: true });
  assert.equal(dryHook.allow, false); assert.equal(dryHook.pending, true);
  const actualNoHook = cosEvaluate(policy, principal, "files.write", "isi:write", { path: "x.txt" }, {});
  assert.equal(actualNoHook.allow, false);
});

test("oauth: redirect URI validator rejects localhost-prefix tricks (DCR + CIMD)", async () => {
  assert.equal(isAllowedRedirectUri("http://localhost.attacker.example/cb"), false);
  assert.equal(isAllowedRedirectUri("http://127.0.0.1.attacker.example/cb"), false);
  assert.equal(isAllowedRedirectUri("http://localhost:8080/cb"), true);
  assert.equal(isAllowedRedirectUri("http://127.0.0.1/cb"), true);
  assert.equal(isAllowedRedirectUri("https://claude.example/cb"), true);
  assert.equal(isAllowedRedirectUri("https://user:pass@claude.example/cb"), false);
  const oauth = new OAuthServer({
    issuer: "https://isi.example.com", resource: "https://isi.example.com/mcp",
    resolveUser: () => ({ userId: "michael", scopes: ["isi:read"] }),
    fetchJson: async (url) => ({ client_id: url, redirect_uris: ["http://localhost.attacker.example/cb"] }),
  });
  assert.throws(() => oauth.registerClient({ redirect_uris: ["http://localhost.attacker.example/cb"] }));
  assert.equal(await oauth.resolveClient("https://evil.example/client.json"), null);
});

test("oauth: SSRF guards — private IP, localhost without opt-in, user checked before fetch", async () => {
  assert.equal(isPrivateIp("127.0.0.1"), true);
  assert.equal(isPrivateIp("10.0.0.5"), true);
  assert.equal(isPrivateIp("169.254.169.254"), true);
  assert.equal(isPrivateIp("::ffff:127.0.0.1"), true);
  assert.equal(isPrivateIp("8.8.8.8"), false);
  let fetched = false;
  const oauth = new OAuthServer({
    issuer: "https://isi.example.com", resource: "https://isi.example.com/mcp",
    resolveUser: () => null,
    fetchJson: async (url) => { fetched = true; return { client_id: url, redirect_uris: ["https://x.example/cb"] }; },
  });
  assert.equal(await oauth.resolveClient("https://127.0.0.1:8080/admin"), null);
  assert.equal(await oauth.resolveClient("http://localhost:8080/client.json"), null);
  assert.equal(fetched, false);
  const q = new URLSearchParams({
    response_type: "code", client_id: "https://claude.example/client.json",
    redirect_uri: "https://claude.example/cb", code_challenge: "abc",
    code_challenge_method: "S256", scope: "isi:read",
  });
  await assert.rejects(() => oauth.authorize(q, {}), /access_denied/);
  assert.equal(fetched, false); // no fetch for unauthenticated authorize
});

test("oauth: refresh-token reuse revokes the whole family; expired records prune", async () => {
  const oauth = new OAuthServer({
    issuer: "https://isi.example.com", resource: "https://isi.example.com/mcp",
    resolveUser: () => ({ userId: "michael", scopes: ["isi:read"] }),
  });
  const client = oauth.registerClient({ redirect_uris: ["https://app.example/cb"] });
  const verifier = randomBytes(32).toString("base64url");
  const challenge = createHash("sha256").update(verifier).digest("base64url");
  const redirect = await oauth.authorize(new URLSearchParams({
    response_type: "code", client_id: client.clientId, redirect_uri: "https://app.example/cb",
    code_challenge: challenge, code_challenge_method: "S256", scope: "isi:read",
  }), {});
  const code = new URL(redirect).searchParams.get("code") as string;
  const first = oauth.token(new URLSearchParams({
    grant_type: "authorization_code", code, client_id: client.clientId,
    redirect_uri: "https://app.example/cb", code_verifier: verifier,
  })) as { access_token: string; refresh_token: string };
  const second = oauth.token(new URLSearchParams({
    grant_type: "refresh_token", refresh_token: first.refresh_token,
  })) as { access_token: string; refresh_token: string };
  assert.ok(oauth.authenticate({ authorization: `Bearer ${second.access_token}` }));
  // Replay the consumed token: family (incl. successor) must die.
  assert.throws(
    () => oauth.token(new URLSearchParams({ grant_type: "refresh_token", refresh_token: first.refresh_token })),
    /reuse/,
  );
  assert.equal(oauth.authenticate({ authorization: `Bearer ${second.access_token}` }), null);
  assert.throws(() => oauth.token(new URLSearchParams({
    grant_type: "refresh_token", refresh_token: second.refresh_token,
  })));
  // Pruning bounds storage.
  oauth.codes.set("x", { clientId: "c", redirectUri: "https://a.example/cb", challenge: "c", userId: "u", scopes: ["isi:read"], expires: 1 });
  oauth.cimdCache.set("https://a.example/c.json", { info: client, expires: 1 });
  oauth.prune();
  assert.equal(oauth.codes.has("x"), false);
  assert.equal(oauth.cimdCache.size, 0);
});

test("sandbox: case-insensitive secrets, secret symlink, dangling symlink, listing aliases", () => {
  const root = tmp();
  writeFileSync(join(root, ".env"), "SECRET=1\n");
  writeFileSync(join(root, "ok.txt"), "ok\n");
  mkdirSync(join(root, ".ssh"));
  writeFileSync(join(root, ".ssh", "config"), "x");
  symlinkSync(join(root, ".env"), join(root, "config.txt"));
  symlinkSync(join(root, ".ssh"), join(root, "linked"));
  symlinkSync(join(root, "missing-target"), join(root, "dangling.txt"));
  symlinkSync("/etc", join(root, "outside"));
  assert.equal(isSecretPath(".ENV"), true);
  assert.equal(isSecretPath(".SSH/config"), true);
  assert.throws(() => readFile(root, "config.txt"), /secret/);
  assert.throws(() => writeFile(root, "config.txt", "pwn"), /secret/);
  assert.throws(() => resolveInSandbox(root, "dangling.txt"), /dangling symlink/);
  assert.throws(() => writeFile(root, "dangling.txt", "pwn"), /dangling symlink/);
  assert.throws(() => readFile(root, "outside/passwd"), /escapes/);
  const listed = listFiles(root);
  assert.ok(listed.includes("ok.txt"));
  assert.ok(!listed.some((f) => f.includes(".ssh") || f.includes("linked") || f.includes("outside") || f.includes(".env")));
  assert.equal(readFileSync(join(root, ".env"), "utf8"), "SECRET=1\n");
});

test("sandbox: FIFO write/read rejected without hanging; type validation", () => {
  const root = tmp();
  try { execFileSync("mkfifo", [join(root, "pipe")]); } catch { return; } // no mkfifo: skip
  assert.throws(() => writeFile(root, "pipe", "x"), /not a file/);
  assert.throws(() => readFile(root, "pipe"), /not a file/);
  assert.throws(() => writeFile(root, "x.txt", undefined as unknown as string), /must be a string/);
  assert.equal(existsSync(join(root, "x.txt")), false);
});

test("tools: files.write without content does not write 'undefined'; internal reads use sandbox", async () => {
  const root = tmp();
  writeFileSync(join(root, "README.md"), "# x\n");
  mkdirSync(join(root, ".isi"));
  const outside = tmp();
  writeFileSync(join(outside, "build-status.json"), JSON.stringify({ secret: "outside" }));
  symlinkSync(join(outside, "build-status.json"), join(root, ".isi", "build-status.json"));
  const server = new IsiMcpServer({
    issuer: "https://isi.example.com", projectRoot: root, projectName: "fixture",
    resolveUser: (h) => h["x-user"] ? { userId: "michael", scopes: ["isi:read", "isi:write", "isi:exec", "isi:admin"] } : null,
    fetchJson: async (url) => ({ client_id: url, redirect_uris: ["https://claude.example/cb"] }),
  });
  const verifier = randomBytes(32).toString("base64url");
  const challenge = createHash("sha256").update(verifier).digest("base64url");
  const auth = await server.handle({
    method: "GET", headers: { "x-user": "1" }, body: "",
    url: `/oauth/authorize?${new URLSearchParams({
      response_type: "code", client_id: "https://claude.example/client.json",
      redirect_uri: "https://claude.example/cb", code_challenge: challenge,
      code_challenge_method: "S256", scope: "isi:read isi:write",
    })}`,
  });
  const code = new URL(auth.headers["location"]).searchParams.get("code") as string;
  const tok = await server.handle({
    method: "POST", url: "/oauth/token", headers: {},
    body: new URLSearchParams({
      grant_type: "authorization_code", code, client_id: "https://claude.example/client.json",
      redirect_uri: "https://claude.example/cb", code_verifier: verifier,
    }).toString(),
  });
  const token = JSON.parse(tok.body).access_token as string;
  const rpc = async (method: string, params: unknown, sid?: string) => server.handle({
    method: "POST", url: "/mcp",
    headers: { authorization: `Bearer ${token}`, ...(sid ? { "mcp-session-id": sid } : {}) },
    body: JSON.stringify({ jsonrpc: "2.0", id: 1, method, params }),
  });
  const init = await rpc("initialize", { protocolVersion: "2025-06-18" });
  const sid = init.headers["mcp-session-id"];
  const call = async (name: string, args: unknown) =>
    JSON.parse((await rpc("tools/call", { name, arguments: args }, sid)).body).result;
  const bad = await call("files.write", { path: "victim.txt" });
  assert.equal(bad.isError, true);
  assert.equal(existsSync(join(root, "victim.txt")), false);
  const build = await call("build.status", {});
  assert.equal(build.isError, true);
  assert.doesNotMatch(build.content[0].text, /outside/);
  // Session enforcement: no session, then DELETE, then reuse must 404.
  const noSession = await rpc("tools/call", { name: "project.info", arguments: {} });
  assert.equal(noSession.status, 404);
  const del = await server.handle({
    method: "DELETE", url: "/mcp", body: "",
    headers: { authorization: `Bearer ${token}`, "mcp-session-id": sid },
  });
  assert.equal(del.status, 204);
  const afterDelete = await rpc("tools/call", { name: "project.info", arguments: {} }, sid);
  assert.equal(afterDelete.status, 404);
  // Malformed request target returns HTTP error, does not throw.
  const malformed = await server.handle({ method: "GET", url: "//", headers: {}, body: "" });
  assert.ok(malformed.status >= 400);
});

test("runArgv: SIGTERM-ignoring child is SIGKILLed after grace", async () => {
  const root = tmp();
  writeFileSync(join(root, "stubborn.mjs"),
    "process.on('SIGTERM', () => {}); setTimeout(() => {}, 60000);\n");
  const started = Date.now();
  const result = await runArgv(["node", "stubborn.mjs"], root, 300, 300);
  assert.ok(Date.now() - started < 5000, "must not hang");
  assert.notEqual(result.code, 0);
});
