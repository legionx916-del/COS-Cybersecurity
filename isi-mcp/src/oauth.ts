import { createHash, randomBytes, timingSafeEqual } from "node:crypto";
import { lookup } from "node:dns/promises";
import { isIP } from "node:net";
import type { Principal, Scope } from "./types.ts";

/** OAuth 2.1 authorization server for ISI MCP.
 *  - Authorization Code + PKCE (S256) only. No implicit, no password grant.
 *  - Client ID Metadata Documents (CIMD): client_id is an https URL whose
 *    JSON document describes the client (Claude/ChatGPT style).
 *  - Dynamic Client Registration (RFC 7591) as fallback.
 *  - Opaque access/refresh tokens, stored only as SHA-256 hashes.
 *    Refresh tokens rotate; replaying a consumed refresh token revokes
 *    the whole token family (Macroscope 2026-12-14).
 *  - CIMD fetching is SSRF-guarded: the signed-in user is checked BEFORE
 *    any fetch, localhost/private destinations are refused (localhost
 *    only via explicit opt-in), DNS answers are validated against
 *    private ranges, and the body is size- and time-capped while
 *    streaming. Residual: DNS rebinding between check and connect is
 *    only fully closed by pinning the validated address at connect
 *    time, which fetch() cannot do; hosts needing that guarantee should
 *    front CIMD fetches with an egress proxy.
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
  /** Explicit opt-in: allow http://localhost CIMD documents (local dev). */
  allowLocalhostCimd?: boolean;
  cimdMaxBytes?: number;
  cimdTimeoutMs?: number;
}
interface CodeRec { clientId: string; redirectUri: string; challenge: string; userId: string; scopes: Scope[]; expires: number; }
interface TokenRec {
  userId: string; clientId: string; scopes: Scope[]; expires: number;
  kind: "access" | "refresh"; familyId: string;
}

const ALL_SCOPES: Scope[] = ["isi:read", "isi:write", "isi:exec", "isi:admin"];
const MAX_REGISTERED_CLIENTS = 1000;
const hash = (s: string): string => createHash("sha256").update(s).digest("hex");
const b64url = (b: Buffer): string => b.toString("base64url");

/** True for loopback/private/link-local/reserved IP literals. */
export function isPrivateIp(ip: string): boolean {
  const v = isIP(ip);
  if (v === 4) {
    const [a, b] = ip.split(".").map(Number);
    return a === 0 || a === 10 || a === 127 ||
      (a === 169 && b === 254) || (a === 172 && b >= 16 && b <= 31) ||
      (a === 192 && b === 168) || (a === 192 && b === 0) ||
      (a === 198 && (b === 18 || b === 19)) || a >= 224;
  }
  if (v === 6) {
    const low = ip.toLowerCase();
    if (low === "::1" || low === "::") return true;
    if (low.startsWith("fe8") || low.startsWith("fe9") || low.startsWith("fea") || low.startsWith("feb")) return true;
    if (low.startsWith("fc") || low.startsWith("fd")) return true;
    const mapped = /^::ffff:(\d+\.\d+\.\d+\.\d+)$/.exec(low);
    if (mapped) return isPrivateIp(mapped[1]);
    return false;
  }
  return true; // unparseable: fail closed
}
function isLoopbackHost(hostname: string): boolean {
  const host = hostname.toLowerCase().replace(/^\[|\]$/g, "");
  return host === "localhost" || host === "127.0.0.1" || host === "::1";
}

/** A redirect URI an authorization code may be sent to: HTTPS, or HTTP
 *  only when the parsed hostname is EXACTLY loopback. Prefix tricks like
 *  http://localhost.attacker.example are rejected because the hostname
 *  is parsed, never prefix-matched. Shared by DCR and CIMD. */
export function isAllowedRedirectUri(raw: unknown): raw is string {
  if (typeof raw !== "string" || raw.length > 2048) return false;
  let url: URL;
  try { url = new URL(raw); } catch { return false; }
  if (url.username || url.password || url.hash) return false;
  if (url.protocol === "https:") {
    return isLoopbackHost(url.hostname) || !(isIP(url.hostname) && isPrivateIp(url.hostname));
  }
  if (url.protocol === "http:") return isLoopbackHost(url.hostname);
  return false;
}

export class OAuthServer {
  cfg: OAuthConfig;
  registered = new Map<string, ClientInfo>();
  cimdCache = new Map<string, { info: ClientInfo; expires: number }>();
  codes = new Map<string, CodeRec>();
  tokens = new Map<string, TokenRec>(); // keyed by token hash
  /** Consumed refresh-token hashes -> family, for replay revocation. */
  consumedRefresh = new Map<string, { familyId: string; expires: number }>();
  constructor(cfg: OAuthConfig) { this.cfg = cfg; }

  /** Drop expired codes/tokens/CIMD entries/consumed-refresh records so a
   *  long-lived sidecar's memory is bounded by live grants, not history. */
  prune(now = Date.now()): void {
    for (const [k, v] of this.codes) if (v.expires < now) this.codes.delete(k);
    for (const [k, v] of this.tokens) if (v.expires < now) this.tokens.delete(k);
    for (const [k, v] of this.cimdCache) if (v.expires < now) this.cimdCache.delete(k);
    for (const [k, v] of this.consumedRefresh) if (v.expires < now) this.consumedRefresh.delete(k);
  }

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

  private async assertPublicHost(url: URL): Promise<void> {
    const host = url.hostname.replace(/^\[|\]$/g, "");
    if (isLoopbackHost(host)) {
      if (!this.cfg.allowLocalhostCimd) throw new Error("localhost CIMD not enabled");
      return;
    }
    if (isIP(host)) {
      if (isPrivateIp(host)) throw new Error("private CIMD host refused");
      return;
    }
    if (host.endsWith(".local") || host.endsWith(".internal") || !host.includes(".")) {
      throw new Error("non-public CIMD host refused");
    }
    // When the host injects fetchJson (tests / its own egress layer), that
    // layer owns transport safety; DNS validation applies to our fetch.
    if (this.cfg.fetchJson) return;
    const answers = await lookup(host, { all: true, verbatim: true });
    if (answers.length === 0 || answers.some((a) => isPrivateIp(a.address))) {
      throw new Error("CIMD host resolves to a private address");
    }
  }

  private async fetchCimd(url: string): Promise<unknown> {
    const maxBytes = this.cfg.cimdMaxBytes ?? 64 * 1024;
    const timeoutMs = this.cfg.cimdTimeoutMs ?? 5000;
    const r = await fetch(url, {
      headers: { accept: "application/json" },
      redirect: "error",
      signal: AbortSignal.timeout(timeoutMs),
    });
    if (!r.ok) throw new Error(`CIMD fetch ${r.status}`);
    const declared = Number(r.headers.get("content-length") ?? 0);
    if (Number.isFinite(declared) && declared > maxBytes) throw new Error("CIMD document too large");
    if (!r.body) throw new Error("CIMD response has no body");
    const reader = r.body.getReader();
    const chunks: Uint8Array[] = [];
    let total = 0;
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      total += value.byteLength;
      if (total > maxBytes) {
        await reader.cancel().catch(() => undefined);
        throw new Error("CIMD document too large");
      }
      chunks.push(value);
    }
    return JSON.parse(Buffer.concat(chunks).toString("utf8")) as unknown;
  }

  async resolveClient(clientId: string): Promise<ClientInfo | null> {
    this.prune();
    if (typeof clientId !== "string" || clientId.length > 2048) return null;
    if (this.registered.has(clientId)) return this.registered.get(clientId) as ClientInfo;
    let url: URL;
    try { url = new URL(clientId); } catch { return null; }
    if (url.username || url.password || url.hash) return null;
    const isLocal = isLoopbackHost(url.hostname);
    if (url.protocol === "http:") {
      if (!isLocal || !this.cfg.allowLocalhostCimd) return null;
    } else if (url.protocol !== "https:") return null;
    const cached = this.cimdCache.get(clientId);
    if (cached && cached.expires > Date.now()) return cached.info;
    try {
      await this.assertPublicHost(url);
      const doc = (this.cfg.fetchJson
        ? await this.cfg.fetchJson(clientId)
        : await this.fetchCimd(clientId)) as Record<string, unknown>;
      if (!doc || typeof doc !== "object" || doc["client_id"] !== clientId) return null;
      const redirectUris = doc["redirect_uris"];
      if (!Array.isArray(redirectUris) || redirectUris.length === 0 || redirectUris.length > 20 ||
          !redirectUris.every(isAllowedRedirectUri)) return null;
      const info: ClientInfo = {
        clientId, redirectUris: redirectUris as string[],
        name: typeof doc["client_name"] === "string" ? doc["client_name"].slice(0, 200) : clientId,
      };
      this.cimdCache.set(clientId, { info, expires: Date.now() + 3600_000 });
      return info;
    } catch { return null; }
  }

  registerClient(body: Record<string, unknown>): ClientInfo {
    this.prune();
    if (this.registered.size >= MAX_REGISTERED_CLIENTS) {
      throw new Error("client registration limit reached");
    }
    const redirectUris = body["redirect_uris"];
    if (!Array.isArray(redirectUris) || redirectUris.length === 0 || redirectUris.length > 20 ||
        !redirectUris.every(isAllowedRedirectUri)) {
      throw new Error("redirect_uris must be non-empty https (or exact-loopback http) URIs");
    }
    const info: ClientInfo = {
      clientId: `isi-client-${randomBytes(16).toString("hex")}`,
      redirectUris: redirectUris as string[],
      name: typeof body["client_name"] === "string" ? body["client_name"].slice(0, 200) : "registered client",
    };
    this.registered.set(info.clientId, info);
    return info;
  }

  /** Returns redirect URL with ?code=... or throws with an OAuth error code. */
  async authorize(params: URLSearchParams, headers: Record<string, string>): Promise<string> {
    this.prune();
    if (params.get("response_type") !== "code") throw new Error("unsupported_response_type");
    const clientId = params.get("client_id") ?? "";
    const redirectUri = params.get("redirect_uri") ?? "";
    const challenge = params.get("code_challenge") ?? "";
    if (params.get("code_challenge_method") !== "S256" || !challenge) throw new Error("invalid_request: PKCE S256 required");
    // Check the signed-in user BEFORE resolving/fetching the client
    // document, so unauthenticated requests cannot drive server-side
    // fetches (SSRF) at all.
    const user = this.cfg.resolveUser(headers);
    if (!user) throw new Error("access_denied: no signed-in ISI user");
    const client = await this.resolveClient(clientId);
    if (!client) throw new Error("invalid_client");
    if (!client.redirectUris.includes(redirectUri)) throw new Error("invalid_request: redirect_uri not registered for client");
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

  private issue(
    userId: string, clientId: string, scopes: Scope[],
    familyId: string = randomBytes(16).toString("hex"),
  ): Record<string, unknown> {
    const ttl = this.cfg.accessTokenTtlSec ?? 3600;
    const access = b64url(randomBytes(32));
    const refresh = b64url(randomBytes(32));
    this.tokens.set(hash(access), {
      userId, clientId, scopes, expires: Date.now() + ttl * 1000, kind: "access", familyId,
    });
    this.tokens.set(hash(refresh), {
      userId, clientId, scopes, expires: Date.now() + 30 * 86400_000, kind: "refresh", familyId,
    });
    return { access_token: access, token_type: "Bearer", expires_in: ttl, refresh_token: refresh, scope: scopes.join(" ") };
  }

  private revokeFamily(familyId: string): void {
    for (const [k, v] of this.tokens) if (v.familyId === familyId) this.tokens.delete(k);
  }

  token(form: URLSearchParams): Record<string, unknown> {
    this.prune();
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
      const key = hash(rt);
      const consumed = this.consumedRefresh.get(key);
      if (consumed) {
        // Replay of a rotated refresh token: treat as theft and revoke
        // the entire family, including the attacker's successor chain.
        this.revokeFamily(consumed.familyId);
        throw new Error("invalid_grant: refresh token reuse detected; token family revoked");
      }
      const rec = this.tokens.get(key);
      if (!rec || rec.kind !== "refresh" || rec.expires < Date.now()) {
        if (rec) this.tokens.delete(key);
        throw new Error("invalid_grant: refresh token invalid");
      }
      this.tokens.delete(key); // rotation: old refresh token dies
      this.consumedRefresh.set(key, { familyId: rec.familyId, expires: rec.expires });
      return this.issue(rec.userId, rec.clientId, rec.scopes, rec.familyId);
    }
    throw new Error("unsupported_grant_type");
  }

  authenticate(headers: Record<string, string>): Principal | null {
    const auth = headers["authorization"] ?? headers["Authorization"] ?? "";
    const m = /^Bearer\s+(.+)$/i.exec(auth);
    if (!m) return null;
    const key = hash(m[1].trim());
    const rec = this.tokens.get(key);
    if (!rec || rec.kind !== "access") return null;
    if (rec.expires < Date.now()) { this.tokens.delete(key); return null; }
    return { userId: rec.userId, scopes: rec.scopes, clientId: rec.clientId };
  }
}
