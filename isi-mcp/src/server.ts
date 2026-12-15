import { randomUUID } from "node:crypto";
import { AuditLog } from "./audit.ts";
import { cosEvaluate, DEFAULT_POLICY, type CosPolicy } from "./cos.ts";
import { OAuthServer, type OAuthConfig } from "./oauth.ts";
import { buildTools } from "./tools.ts";
import type { HttpRequest, HttpResponse, Principal, ToolDef } from "./types.ts";

/** Framework-agnostic ISI MCP server core.
 *  Streamable HTTP transport (MCP 2025-06-18 / 2025-03-26): POST /mcp with
 *  JSON-RPC 2.0, Mcp-Session-Id issued at initialize, JSON responses.
 *  GET /mcp returns 405 (server-initiated SSE not offered; spec-allowed).
 *  OAuth 2.1 protects /mcp; discovery via protected-resource metadata. */
export interface IsiServerConfig {
  issuer: string;               // public origin, e.g. https://isi.example.com
  projectRoot: string;
  projectName: string;
  resolveUser: OAuthConfig["resolveUser"];
  policy?: CosPolicy;
  auditFile?: string | null;
  testArgv?: string[];
  buildArgv?: string[];
  fetchJson?: OAuthConfig["fetchJson"];
  allowLocalhostCimd?: boolean;
  approvalHook?: (principal: Principal, tool: string, args: Record<string, unknown>) => Promise<boolean>;
}
const PROTOCOL_VERSIONS = ["2025-06-18", "2025-03-26", "2024-11-05"];
const json = (status: number, body: unknown, headers: Record<string, string> = {}): HttpResponse =>
  ({ status, headers: { "content-type": "application/json", ...headers }, body: JSON.stringify(body) });

export class IsiMcpServer {
  oauth: OAuthServer;
  audit: AuditLog;
  tools: ToolDef[];
  policy: CosPolicy;
  cfg: IsiServerConfig;
  sessions = new Map<string, { userId: string; clientId: string; createdAt: number }>();
  constructor(cfg: IsiServerConfig) {
    this.cfg = cfg;
    // Host-configured exact test/build argv are allowlisted exactly;
    // caller-supplied argv still needs an exact allowlist match.
    this.policy = cfg.policy ?? {
      ...DEFAULT_POLICY,
      execAllowlist: [
        ...DEFAULT_POLICY.execAllowlist,
        ...(cfg.testArgv ? [cfg.testArgv] : []),
        ...(cfg.buildArgv ? [cfg.buildArgv] : []),
      ],
    };
    this.audit = new AuditLog(cfg.auditFile ?? null);
    const issuer = cfg.issuer.replace(/\/$/, "");
    this.oauth = new OAuthServer({
      issuer, resource: `${issuer}/mcp`,
      resolveUser: cfg.resolveUser, fetchJson: cfg.fetchJson,
      allowLocalhostCimd: cfg.allowLocalhostCimd,
    });
    this.tools = buildTools({
      projectRoot: cfg.projectRoot, projectName: cfg.projectName, audit: this.audit,
      testArgv: cfg.testArgv, buildArgv: cfg.buildArgv,
      cosEvaluate: (tool, args, principal) => {
        const def = this.tools.find((t) => t.name === tool);
        // For exec tools the caller passes argv; for tests.run use configured argv.
        const evalArgs = tool === "tests.run" && cfg.testArgv ? { ...args, argv: cfg.testArgv } : args;
        return cosEvaluate(this.policy, principal, tool, def ? def.scope : null, evalArgs,
          { dryRun: true, approvalHookConfigured: Boolean(cfg.approvalHook) });
      },
    });
  }

  async handle(req: HttpRequest): Promise<HttpResponse> {
    try {
      // URL parsing inside the error boundary: a malformed request target
      // (e.g. "//") must return an HTTP error, never crash the sidecar.
      const url = new URL(req.url, this.cfg.issuer);
      const path = url.pathname;
      if (req.body && req.body.length > 1_048_576) {
        return json(413, { error: "request_too_large" });
      }
      if (path === "/.well-known/oauth-protected-resource" || path === "/.well-known/oauth-protected-resource/mcp") {
        return json(200, this.oauth.protectedResourceMetadata());
      }
      if (path === "/.well-known/oauth-authorization-server") {
        return json(200, this.oauth.authorizationServerMetadata());
      }
      if (path === "/oauth/register" && req.method === "POST") {
        const info = this.oauth.registerClient(JSON.parse(req.body || "{}") as Record<string, unknown>);
        return json(201, { client_id: info.clientId, client_name: info.name, redirect_uris: info.redirectUris, token_endpoint_auth_method: "none" });
      }
      if (path === "/oauth/authorize" && req.method === "GET") {
        const redirect = await this.oauth.authorize(url.searchParams, req.headers);
        return { status: 302, headers: { location: redirect }, body: "" };
      }
      if (path === "/oauth/token" && req.method === "POST") {
        return json(200, this.oauth.token(new URLSearchParams(req.body)));
      }
      if (path === "/mcp") return this.handleMcp(req);
      if (path === "/healthz") return json(200, { ok: true, project: this.cfg.projectName });
      return json(404, { error: "not_found", path });
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      const status = msg.startsWith("access_denied") ? 403 : 400;
      return json(status, { error: msg.split(":")[0], error_description: msg });
    }
  }

  private async handleMcp(req: HttpRequest): Promise<HttpResponse> {
    const principal = this.oauth.authenticate(req.headers);
    if (!principal) {
      const meta = `${this.cfg.issuer.replace(/\/$/, "")}/.well-known/oauth-protected-resource`;
      return json(401, { error: "unauthorized" },
        { "www-authenticate": `Bearer resource_metadata="${meta}", scope="isi:read"` });
    }
    if (req.method === "GET") return json(405, { error: "method_not_allowed", detail: "POST JSON-RPC to /mcp; server-initiated SSE not offered" });
    if (req.method === "DELETE") {
      const sid = req.headers["mcp-session-id"] ?? "";
      const session = this.sessions.get(sid);
      if (!session || session.userId !== principal.userId || session.clientId !== principal.clientId) {
        return json(404, { error: "session_not_found" });
      }
      this.sessions.delete(sid);
      return { status: 204, headers: {}, body: "" };
    }
    if (req.method !== "POST") return json(405, { error: "method_not_allowed" });
    let rpc: { jsonrpc?: string; id?: unknown; method?: string; params?: Record<string, unknown> };
    try { rpc = JSON.parse(req.body); } catch { return json(400, { jsonrpc: "2.0", id: null, error: { code: -32700, message: "parse error" } }); }
    const id = rpc.id ?? null;
    const reply = (result: unknown, headers: Record<string, string> = {}): HttpResponse =>
      json(200, { jsonrpc: "2.0", id, result }, headers);
    const rpcError = (code: number, message: string): HttpResponse =>
      json(200, { jsonrpc: "2.0", id, error: { code, message } });

    if (rpc.method === "initialize") {
      const asked = String((rpc.params?.["protocolVersion"] as string) ?? "");
      const version = PROTOCOL_VERSIONS.includes(asked) ? asked : PROTOCOL_VERSIONS[0];
      const sid = randomUUID();
      // Bound session storage; oldest sessions expire first.
      if (this.sessions.size >= 1000) {
        const oldest = this.sessions.keys().next().value;
        if (oldest) this.sessions.delete(oldest);
      }
      this.sessions.set(sid, { userId: principal.userId, clientId: principal.clientId, createdAt: Date.now() });
      this.audit.record({ userId: principal.userId, clientId: principal.clientId, action: "mcp.initialize", target: this.cfg.projectName, decision: "allow", detail: version });
      return reply({
        protocolVersion: version,
        capabilities: { tools: { listChanged: false } },
        serverInfo: { name: `isi-${this.cfg.projectName}`, version: "0.1.0" },
        instructions: "ISI governed project tools. COS policy applies to every call; all calls are audit-logged.",
      }, { "mcp-session-id": sid });
    }
    // Every post-initialize request must carry a live session id bound to
    // this principal; a terminated (DELETE) session cannot execute tools.
    const sid = req.headers["mcp-session-id"] ?? "";
    const session = this.sessions.get(sid);
    if (!session || session.userId !== principal.userId || session.clientId !== principal.clientId) {
      return json(404, { error: "session_not_found" });
    }
    if (rpc.method === "notifications/initialized" || (rpc.method ?? "").startsWith("notifications/")) {
      return { status: 202, headers: {}, body: "" };
    }
    if (rpc.method === "ping") return reply({});
    if (rpc.method === "tools/list") {
      return reply({ tools: this.tools.map((t) => ({ name: t.name, description: t.description, inputSchema: t.inputSchema })) });
    }
    if (rpc.method === "tools/call") {
      const name = String(rpc.params?.["name"] ?? "");
      const args = (rpc.params?.["arguments"] as Record<string, unknown>) ?? {};
      const def = this.tools.find((t) => t.name === name);
      const evalArgs = name === "tests.run" && this.cfg.testArgv ? { ...args, argv: this.cfg.testArgv } : args;
      const decision = cosEvaluate(this.policy, principal, name, def ? def.scope : null, evalArgs,
        { approvalHookConfigured: Boolean(this.cfg.approvalHook) });
      if (!def || !decision.allow) {
        this.audit.record({ userId: principal.userId, clientId: principal.clientId, action: `tool:${name}`, target: this.cfg.projectName, decision: "deny", detail: decision.reason });
        return reply({ content: [{ type: "text", text: `COS denied: ${decision.reason}` }], isError: true });
      }
      if (this.policy.approvalRequiredTools.includes(name)) {
        const approved = this.cfg.approvalHook ? await this.cfg.approvalHook(principal, name, args) : false;
        if (!approved) {
          this.audit.record({ userId: principal.userId, clientId: principal.clientId, action: `tool:${name}`, target: this.cfg.projectName, decision: "deny", detail: "human approval required and not granted" });
          return reply({ content: [{ type: "text", text: "COS denied: human approval required and not granted" }], isError: true });
        }
      }
      try {
        const result = await def.handler(args, { principal, projectRoot: this.cfg.projectRoot });
        this.audit.record({ userId: principal.userId, clientId: principal.clientId, action: `tool:${name}`, target: this.cfg.projectName, decision: "allow", detail: "ok" });
        return reply({ content: [{ type: "text", text: JSON.stringify(result, null, 2) }], structuredContent: result, isError: false });
      } catch (err) {
        const msg = err instanceof Error ? err.message : String(err);
        this.audit.record({ userId: principal.userId, clientId: principal.clientId, action: `tool:${name}`, target: this.cfg.projectName, decision: "error", detail: msg });
        return reply({ content: [{ type: "text", text: `Error: ${msg}` }], isError: true });
      }
    }
    return rpcError(-32601, `method not found: ${String(rpc.method)}`);
  }
}
