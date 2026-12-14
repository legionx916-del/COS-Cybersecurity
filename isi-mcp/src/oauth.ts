import { createHash, randomBytes, timingSafeEqual } from "node:crypto";
import type { Principal, Scope } from "./types.ts";

/** OAuth 2.1 authorization server for ISI MCP.
 *  - Authorization Code + PKCE (S256) only. No implicit, no password grant.
 *  - Client ID Metadata Documents (CIMD): client_id is an https URL whose
 *    JSON document describes the client (Claude/ChatGPT style).
 *  - Dynamic Client Registration (RFC 7591) as fallback.
 *  - Opaque access/refresh tokens, stored only as SHA-256 hashes.
 *  - NO API keys, NO passwords, NO cookies are accepted anywhere here.
 *  The host app supplies `resolveUser`: it maps its own signed-in session
 *  (however the app does login) to a userId + granted scopes. If it returns
 *  null, authorization is refused. Default resolver refuses everyone. */
export interface ClientInfo { clientId: string; redirectUris: string[]; name: string; }
export interface OAuthConfig {
  issuer: string;               // e.g. https://isi.example.com
  resource: string;             // e.g. https://isi.example.com/mcp
  resolveUser: (headers: Record<string, string>) => { userId: string; scopes: Scope[] } | null;
  fetchJson?: (url: string) => Promise<unknown>; // injectable for tests
  accessTokenTtlSec?: number;
}
interface CodeRec { clientId: string; redirectUri: string; challenge: string; userId: string; scopes: Scope[]; expires: number; }
interface TokenRec { userId: string; clientId: string; scopes: Scope[]; expires: number; kind: "access" | "refresh"; }

const ALL_SCOPES: Scope[] = ["isi:read", "isi:write", "isi:exec", "isi:admin"];
const hash = (s: string): string => createHash("sha256").update(s).digest("hex");
const b64url = (b: Buffer): string => b.toString("base64url");

export class OAuthServer {
  cfg: OAuthConfig;
  registered = new Map<string, ClientInfo>();
  cimdCache = new Map<string, { info: ClientInfo; expires: number }>();
  codes = new Map<string, CodeRec>();
  tokens = new Map<string, TokenRec>(); // keyed by token hash
  constructor(cfg: OAuthConfig) { this.cfg = cfg; }

  protectedResourceMetadata(): Record<string, unknown> {
    return {
      resource: this.cfg.resource,
      authorization_servers: [this.cfg.issuer],
      scopes_supported: ALL_SCOPES,
      bearer_methods_supported: ["header"],
      resource_name: "ISI MCP",
    };
  }
  authorizationServerMetadata(): Record<string, unknown> {
    const i = this.cfg.issuer.replace(/\/$/, "");
    return {
      issuer: i,
      authorization_endpoint: `${i}/oauth/authorize`,
      token_endpoint: `${i}/oauth/token`,
      registration_endpoint: `${i}/oauth/register`,
      response_types_supported: ["code"],
      grant_types_supported: ["authorization_code", "refresh_token"],
      code_challenge_methods_supported: ["S256"],
      token_endpoint_auth_methods_supported: ["none"],
      scopes_supported: ALL_SCOPES,
      client_id_metadata_document_supported: true,
    };
  }

  async resolveClient(clientId: string): Promise<ClientInfo | null> {
    if (this.registered.has(clientId)) return this.registered.get(clientId) as ClientInfo;
    // CIMD: client_id must be an https URL (http allowed only for localhost dev).
    let url: URL;
    try { url = new URL(clientId); } catch { return null; }
    const isLocal = url.hostname === "localhost" || url.hostname === "127.0.0.1";
    if (url.protocol !== "https:" && !(isLocal && url.protocol === "http:")) return null;
    const cached = this.cimdCache.get(clientId);
    if (cached && cached.expires > Date.now()) return cached.info;
    const fetchJson = this.cfg.fetchJson ?? (async (u: string) => {
      const r = await fetch(u, { headers: { accept: "application/json" }, redirect: "error" });
      if (!r.ok) throw new Error(`CIMD fetch ${r.status}`);
      return r.json();
    });
    try {
      const doc = (await fetchJson(clientId)) as Record<string, unknown>;
      if (doc["client_id"] !== clientId) return null;
      const redirectUris = doc["redirect_uris"];
      if (!Array.isArray(redirectUris) || !redirectUris.every((x) => typeof x === "string")) return null;
      const info: ClientInfo = {
        clientId, redirectUris: redirectUris as string[],
        name: typeof doc["client_name"] === "string" ? doc["client_name"] : clientId,
      };
      this.cimdCache.set(clientId, { info, expires: Date.now() + 3600_000 });
      return info;
    } catch { return null; }
  }

  registerClient(body: Record<string, unknown>): ClientInfo {
    const redirectUris = body["redirect_uris"];
    if (!Array.isArray(redirectUris) || redirectUris.length === 0 ||
        !redirectUris.every((x) => typeof x === "string" && /^https:\/\//.test(x) || /^http:\/\/(localhost|127\.0\.0\.1)/.test(String(x)))) {
      throw new Error("redirect_uris must be non-empty https (or localhost) URIs");
    }
    const info: ClientInfo = {
      clientId: `isi-client-${randomBytes(16).toString("hex")}`,
      redirectUris: redirectUris as string[],
      name: typeof body["client_name"] === "string" ? body["client_name"] : "registered client",
    };
    this.registered.set(info.clientId, info);
    return info;
  }

  /** Returns redirect URL with ?code=... or throws with an OAuth error code. */
  async authorize(params: URLSearchParams, headers: Record<string, string>): Promise<string> {
    if (params.get("response_type") !== "code") throw new Error("unsupported_response_type");
    const clientId = params.get("client_id") ?? "";
    const redirectUri = params.get("redirect_uri") ?? "";
    const challenge = params.get("code_challenge") ?? "";
    if (params.get("code_challenge_method") !== "S256" || !challenge) throw new Error("invalid_request: PKCE S256 required");
    const client = await this.resolveClient(clientId);
    if (!client) throw new Error("invalid_client");
    if (!client.redirectUris.includes(redirectUri)) throw new Error("invalid_request: redirect_uri not registered for client");
    const user = this.cfg.resolveUser(headers);
    if (!user) throw new Error("access_denied: no signed-in ISI user");
    const requested = (params.get("scope") ?? "isi:read").split(" ").filter(Boolean) as Scope[];
    const scopes = requested.filter((s) => user.scopes.includes(s) && ALL_SCOPES.includes(s));
    if (scopes.length === 0) throw new Error("invalid_scope");
    const code = b64url(randomBytes(32));
    this.codes.set(hash(code), {
      clientId, redirectUri, challenge, userId: user.userId, scopes,
      expires: Date.now() + 300_000,
    });
    const u = new URL(redirectUri);
    u.searchParams.set("code", code);
    const state = params.get("state");
    if (state) u.searchParams.set("state", state);
    return u.toString();
  }

  private issue(userId: string, clientId: string, scopes: Scope[]): Record<string, unknown> {
    const ttl = this.cfg.accessTokenTtlSec ?? 3600;
    const access = b64url(randomBytes(32));
    const refresh = b64url(randomBytes(32));
    this.tokens.set(hash(access), { userId, clientId, scopes, expires: Date.now() + ttl * 1000, kind: "access" });
    this.tokens.set(hash(refresh), { userId, clientId, scopes, expires: Date.now() + 30 * 86400_000, kind: "refresh" });
    return { access_token: access, token_type: "Bearer", expires_in: ttl, refresh_token: refresh, scope: scopes.join(" ") };
  }

  token(form: URLSearchParams): Record<string, unknown> {
    const grant = form.get("grant_type");
    if (grant === "authorization_code") {
      const code = form.get("code") ?? "";
      const rec = this.codes.get(hash(code));
      this.codes.delete(hash(code)); // single-use, even on failure
      if (!rec || rec.expires < Date.now()) throw new Error("invalid_grant: code expired or unknown");
      if (rec.clientId !== form.get("client_id")) throw new Error("invalid_grant: client mismatch");
      if (rec.redirectUri !== form.get("redirect_uri")) throw new Error("invalid_grant: redirect_uri mismatch");
      const verifier = form.get("code_verifier") ?? "";
      const digest = createHash("sha256").update(verifier).digest("base64url");
      const a = Buffer.from(digest), b = Buffer.from(rec.challenge);
      if (a.length !== b.length || !timingSafeEqual(a, b)) throw new Error("invalid_grant: PKCE verification failed");
      return this.issue(rec.userId, rec.clientId, rec.scopes);
    }
    if (grant === "refresh_token") {
      const rt = form.get("refresh_token") ?? "";
      const rec = this.tokens.get(hash(rt));
      if (!rec || rec.kind !== "refresh" || rec.expires < Date.now()) throw new Error("invalid_grant: refresh token invalid");
      this.tokens.delete(hash(rt)); // rotation: old refresh token dies
      return this.issue(rec.userId, rec.clientId, rec.scopes);
    }
    throw new Error("unsupported_grant_type");
  }

  authenticate(headers: Record<string, string>): Principal | null {
    const auth = headers["authorization"] ?? headers["Authorization"] ?? "";
    const m = /^Bearer\s+(.+)$/i.exec(auth);
    if (!m) return null;
    const rec = this.tokens.get(hash(m[1].trim()));
    if (!rec || rec.kind !== "access" || rec.expires < Date.now()) return null;
    return { userId: rec.userId, scopes: rec.scopes, clientId: rec.clientId };
  }
}
