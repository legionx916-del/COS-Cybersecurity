import { randomUUID } from 'node:crypto';
import { canonicalJson } from './canonical';
import { loadOrCreateKeyPair, signBytes, verifyBytes, type KeyPair } from './keys';
import { POLICY_VERSION, ROLE_ALLOWLIST, ROLES, policyHash, type Role } from './policy';
import type { StateStore } from './state-store';

/**
 * Agent identity and capability tokens.
 *
 * Every agent (CrewAI, AutoGen, Swarm, or a direct caller) authenticates with a short-lived
 * ML-DSA-65 signed token. The token names one framework, one agent, one role, one session, the
 * exact operations permitted and an expiration. Capability verification is separate from policy
 * evaluation: a valid token only proves who is asking, never that the action is allowed now.
 */

export interface CapabilityClaims {
  iss: 'isi-cos';
  sub: string;
  role: Role;
  aud: string;
  session_id: string;
  capabilities: string[];
  iat: number;
  exp: number;
  jti: string;
  policy_version: string;
  policy_hash: string;
  framework: string;
}

export interface SignedCapability {
  claims: CapabilityClaims;
  alg: 'ML-DSA-65';
  kid: string;
  signature: string;
}

export type CapabilityVerdict =
  | { ok: true; claims: CapabilityClaims }
  | { ok: false; code: string; message: string };

export const INFERENCE_OPERATION = 'inference.route';
const CLOCK_SKEW_SECONDS = 5;
const MAX_TTL_SECONDS = 3600;

export function operationsForRole(role: Role): string[] {
  const tools = ROLE_ALLOWLIST[role] ?? [];
  return [...tools, INFERENCE_OPERATION];
}

export class CapabilityAuthority {
  readonly keyPair: KeyPair;
  private readonly store: StateStore;

  constructor(stateDir: string, store: StateStore) {
    this.store = store;
    this.keyPair = loadOrCreateKeyPair('capability-issuer', 'ml-dsa-65', stateDir);
  }

  get kid(): string {
    return this.keyPair.kid;
  }

  issue(input: {
    agent_id: string;
    role: Role;
    audience: string;
    framework?: string;
    operations?: string[];
    session_id?: string;
    ttl_seconds?: number;
    now?: number;
  }): SignedCapability {
    if (!input.agent_id || !input.agent_id.trim()) throw new Error('agent_id is required to issue a capability.');
    if (!ROLES.includes(input.role)) throw new Error(`${input.role} is not a registered role.`);
    if (!input.audience || !input.audience.trim()) throw new Error('audience is required to issue a capability.');
    const allowed = operationsForRole(input.role);
    const requested = input.operations ?? allowed;
    for (const operation of requested) {
      if (!allowed.includes(operation)) {
        throw new Error(`Role ${input.role} cannot be issued capability ${operation}.`);
      }
    }
    if (requested.length === 0) throw new Error('A capability token needs at least one operation.');
    const ttl = Math.max(1, Math.min(input.ttl_seconds ?? 300, MAX_TTL_SECONDS));
    const now = input.now ?? Math.floor(Date.now() / 1000);
    const claims: CapabilityClaims = {
      iss: 'isi-cos',
      sub: input.agent_id,
      role: input.role,
      aud: input.audience,
      session_id: input.session_id ?? `ses_${randomUUID()}`,
      capabilities: [...requested].sort(),
      iat: now,
      exp: now + ttl,
      jti: `cap_${randomUUID()}`,
      policy_version: POLICY_VERSION,
      policy_hash: policyHash(),
      framework: input.framework ?? 'direct',
    };
    const signature = signBytes(this.keyPair.privateKey, canonicalJson(claims));
    return { claims, alg: 'ML-DSA-65', kid: this.keyPair.kid, signature };
  }

  verify(
    token: SignedCapability,
    options: { audience?: string; role?: Role; operation?: string; session_id?: string; agent_id?: string; now?: number } = {},
  ): CapabilityVerdict {
    const now = options.now ?? Math.floor(Date.now() / 1000);
    if (!token || typeof token !== 'object' || !token.claims || typeof token.signature !== 'string') {
      return { ok: false, code: 'CAPABILITY_MALFORMED', message: 'The capability token is not a signed claims object.' };
    }
    if (token.alg !== 'ML-DSA-65') {
      return { ok: false, code: 'CAPABILITY_ALGORITHM_UNSUPPORTED', message: 'Only ML-DSA-65 capability tokens are accepted.' };
    }
    if (token.kid !== this.keyPair.kid) {
      return { ok: false, code: 'CAPABILITY_ISSUER_UNKNOWN', message: 'The token was issued by a key that is not this authority.' };
    }
    let validSignature = false;
    try {
      validSignature = verifyBytes(this.keyPair.publicKey, canonicalJson(token.claims), token.signature);
    } catch {
      validSignature = false;
    }
    if (!validSignature) {
      return { ok: false, code: 'CAPABILITY_SIGNATURE_INVALID', message: 'The capability signature does not verify.' };
    }
    const claims = token.claims;
    if (claims.iss !== 'isi-cos') return { ok: false, code: 'CAPABILITY_ISSUER_INVALID', message: 'The token issuer is not isi-cos.' };
    if (!claims.sub) return { ok: false, code: 'CAPABILITY_SUBJECT_MISSING', message: 'The token has no subject.' };
    if (!ROLES.includes(claims.role)) return { ok: false, code: 'CAPABILITY_ROLE_INVALID', message: `${claims.role} is not a registered role.` };
    if (claims.policy_version !== POLICY_VERSION || claims.policy_hash !== policyHash()) {
      return { ok: false, code: 'CAPABILITY_POLICY_MISMATCH', message: 'The token was issued under a different policy version.' };
    }
    if (options.audience && claims.aud !== options.audience) {
      return { ok: false, code: 'CAPABILITY_AUDIENCE_MISMATCH', message: `The token is not valid for audience ${options.audience}.` };
    }
    if (options.role && claims.role !== options.role) {
      return { ok: false, code: 'CAPABILITY_ROLE_MISMATCH', message: `The token names role ${claims.role}, not ${options.role}.` };
    }
    if (options.agent_id && claims.sub !== options.agent_id) {
      return { ok: false, code: 'CAPABILITY_SUBJECT_MISMATCH', message: `The token names agent ${claims.sub}, not ${options.agent_id}.` };
    }
    if (options.session_id && claims.session_id !== options.session_id) {
      return { ok: false, code: 'CAPABILITY_SESSION_MISMATCH', message: 'The token is bound to a different session.' };
    }
    if (options.operation && !claims.capabilities.includes(options.operation)) {
      return { ok: false, code: 'CAPABILITY_OPERATION_DENIED', message: `The token does not carry ${options.operation}.` };
    }
    if (typeof claims.iat !== 'number' || claims.iat > now + CLOCK_SKEW_SECONDS) {
      return { ok: false, code: 'CAPABILITY_NOT_YET_VALID', message: 'The token was issued in the future.' };
    }
    if (typeof claims.exp !== 'number' || claims.exp <= now) {
      return { ok: false, code: 'CAPABILITY_EXPIRED', message: 'The capability has expired.' };
    }
    if (this.store.isRevoked(claims.jti, 'jti')) {
      return { ok: false, code: 'CAPABILITY_REVOKED', message: 'The token has been revoked.' };
    }
    if (this.store.isRevoked(claims.session_id, 'session')) {
      return { ok: false, code: 'CAPABILITY_SESSION_REVOKED', message: 'The session this token belongs to has been revoked.' };
    }
    return { ok: true, claims };
  }

  revokeToken(jti: string): boolean {
    this.store.revoke(jti, 'jti');
    return true;
  }

  revokeSession(sessionId: string): boolean {
    this.store.revoke(sessionId, 'session');
    return true;
  }

  revocations(limit = 50): { id: string; kind: string; revoked_at: number }[] {
    return this.store.listRevocations(limit);
  }
}
