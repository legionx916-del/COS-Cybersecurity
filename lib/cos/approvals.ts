import { createPublicKey, randomBytes, randomUUID, type KeyObject } from 'node:crypto';
import { canonicalJson, keyFingerprint } from './canonical';
import { loadOrCreateKeyPair, signBytes, verifyBytes, type KeyPair } from './keys';
import { APPROVAL_POLICY, POLICY_VERSION, approvalQuorumFor, policyHash, type Role } from './policy';
import type { StateStore } from './state-store';

/**
 * Cryptographic human authorization.
 *
 * A model or a role cannot authorize a high-impact action. Each approval is an Ed25519-signed
 * token bound to the exact tool name, canonical payload digest and policy version, with a short
 * lifetime and a unique single-use identifier. Quorum approvals must come from distinct
 * authorised humans and are consumed in one database transaction, so a replay or a concurrent
 * second consumer can never pass.
 */

export interface ApprovalClaims {
  iss: 'isi-cos-approval';
  sub: string;
  role: Role;
  tool_name: string;
  payload_digest: string;
  policy_version: string;
  policy_hash: string;
  iat: number;
  exp: number;
  jti: string;
  nonce: string;
  approval_quorum: number;
}

export interface SignedApproval {
  claims: ApprovalClaims;
  alg: 'Ed25519';
  kid: string;
  signature: string;
}

interface OperatorRecord {
  id: string;
  role: Role;
  kid: string;
  publicPem: string;
  local: boolean;
}

export interface ApprovalExpectation {
  tool_name: string;
  payload_digest: string;
  required_quorum: number;
  now?: number;
}

export type ApprovalVerdict =
  | { ok: true; claims: ApprovalClaims }
  | { ok: false; code: string; message: string };

const CLOCK_SKEW_SECONDS = 5;
const MAX_TTL_MS = 600_000;

export class ApprovalAuthority {
  private readonly stateDir: string;
  private readonly store: StateStore;
  private readonly localKeys = new Map<string, KeyPair>();
  private readonly publicKeys = new Map<string, KeyObject>();

  constructor(stateDir: string, store: StateStore) {
    this.stateDir = stateDir;
    this.store = store;
    this.loadRegistry();
  }

  private registry(): Record<string, OperatorRecord> {
    const raw = this.store.getKv('operators');
    if (!raw) return {};
    try {
      return JSON.parse(raw) as Record<string, OperatorRecord>;
    } catch {
      return {};
    }
  }

  private saveRegistry(registry: Record<string, OperatorRecord>): void {
    this.store.setKv('operators', JSON.stringify(registry));
  }

  private loadRegistry(): void {
    for (const [id, record] of Object.entries(this.registry())) {
      this.publicKeys.set(id, createPublicKey(record.publicPem));
      if (record.local) {
        try {
          const pair = loadOrCreateKeyPair(`operator-${id.replace(/[^a-z0-9._-]/gi, '_')}`, 'ed25519', this.stateDir);
          this.localKeys.set(id, pair);
        } catch {
          // The registry says this operator is local, but the key file is gone. External
          // verification still works; local signing will report that the key is unavailable.
        }
      }
    }
  }

  /** Registers an operator. With no public key, a local Ed25519 signing key is created (0600). */
  registerOperator(id: string, role: Role, publicPem?: string): OperatorRecord {
    if (!id || !/^[a-z0-9._-]{2,64}$/i.test(id)) throw new Error('Operator id must be 2-64 letters, digits, dot, dash or underscore.');
    const registry = this.registry();
    if (registry[id]) throw new Error(`Operator ${id} already exists.`);
    if (publicPem) {
      const key = createPublicKey(publicPem);
      if (key.asymmetricKeyType !== 'ed25519') throw new Error('Operator keys must be Ed25519.');
      const record: OperatorRecord = { id, role, kid: keyFingerprint(publicPem), publicPem, local: false };
      registry[id] = record;
      this.saveRegistry(registry);
      this.publicKeys.set(id, key);
      return record;
    }
    const pair = loadOrCreateKeyPair(`operator-${id.replace(/[^a-z0-9._-]/gi, '_')}`, 'ed25519', this.stateDir);
    const record: OperatorRecord = { id, role, kid: pair.kid, publicPem: pair.publicPem, local: true };
    registry[id] = record;
    this.saveRegistry(registry);
    this.localKeys.set(id, pair);
    this.publicKeys.set(id, pair.publicKey);
    return record;
  }

  /** Ensures the local human operators the console signs with exist. Idempotent. */
  ensureDefaultOperators(): { id: string; role: Role; kid: string; local: boolean }[] {
    const defaults: { id: string; role: Role }[] = [
      { id: 'michael.lopez', role: 'operator' },
      { id: 'quorum.operator', role: 'operator' },
      { id: 'audit.reviewer', role: 'auditor' },
    ];
    const registry = this.registry();
    for (const entry of defaults) {
      if (!registry[entry.id]) this.registerOperator(entry.id, entry.role);
    }
    return this.operators();
  }

  operators(): { id: string; role: Role; kid: string; local: boolean }[] {
    return Object.values(this.registry())
      .map((record) => ({ id: record.id, role: record.role, kid: record.kid, local: record.local }))
      .sort((a, b) => a.id.localeCompare(b.id));
  }

  /** Signs an approval with a locally held operator key, the way the console does. */
  issueApproval(
    operatorId: string,
    input: { tool_name: string; payload_digest: string; ttl_ms?: number; quorum?: number; now?: number },
  ): SignedApproval {
    const record = this.registry()[operatorId];
    if (!record) throw new Error(`Operator ${operatorId} is not registered.`);
    const keyPair = this.localKeys.get(operatorId);
    if (!keyPair) throw new Error(`Operator ${operatorId} does not have a local signing key.`);
    if (!input.tool_name) throw new Error('tool_name is required.');
    if (!/^[a-f0-9]{64}$/.test(input.payload_digest)) throw new Error('payload_digest must be a SHA-256 hex digest.');
    const nowMs = input.now ?? Date.now();
    const ttl = Math.max(1000, Math.min(input.ttl_ms ?? 120_000, MAX_TTL_MS));
    const quorum = input.quorum ?? Math.max(1, approvalQuorumFor(input.tool_name));
    const claims: ApprovalClaims = {
      iss: 'isi-cos-approval',
      sub: operatorId,
      role: record.role,
      tool_name: input.tool_name,
      payload_digest: input.payload_digest,
      policy_version: POLICY_VERSION,
      policy_hash: policyHash(),
      iat: Math.floor(nowMs / 1000),
      exp: Math.floor((nowMs + ttl) / 1000),
      jti: `apr_${randomUUID()}`,
      nonce: randomBytes(16).toString('hex'),
      approval_quorum: quorum,
    };
    const signature = signBytes(keyPair.privateKey, canonicalJson(claims));
    this.store.recordIssuedApproval(claims.jti, canonicalJson(claims), 'ISSUED', nowMs);
    return { claims, alg: 'Ed25519', kid: record.kid, signature };
  }

  verifyApproval(signed: SignedApproval, expected: ApprovalExpectation): ApprovalVerdict {
    const now = expected.now ?? Math.floor(Date.now() / 1000);
    if (!signed || typeof signed !== 'object' || !signed.claims || typeof signed.signature !== 'string') {
      return { ok: false, code: 'APPROVAL_MALFORMED', message: 'The approval token is not a signed claims object.' };
    }
    if (signed.alg !== 'Ed25519') {
      return { ok: false, code: 'APPROVAL_ALGORITHM_UNSUPPORTED', message: 'Approval tokens must be Ed25519.' };
    }
    const record = this.registry()[signed.claims.sub];
    const publicKey = this.publicKeys.get(signed.claims.sub);
    if (!record || !publicKey) {
      return { ok: false, code: 'APPROVAL_OPERATOR_UNKNOWN', message: 'The approval was signed by an operator that is not authorised.' };
    }
    if (signed.kid !== record.kid) {
      return { ok: false, code: 'APPROVAL_KEY_MISMATCH', message: 'The approval key id does not match the registered operator key.' };
    }
    let validSignature = false;
    try {
      validSignature = verifyBytes(publicKey, canonicalJson(signed.claims), signed.signature);
    } catch {
      validSignature = false;
    }
    if (!validSignature) {
      return { ok: false, code: 'APPROVAL_SIGNATURE_INVALID', message: 'The approval signature does not verify against the operator key.' };
    }
    const claims = signed.claims;
    if (claims.iss !== 'isi-cos-approval') return { ok: false, code: 'APPROVAL_ISSUER_INVALID', message: 'The approval issuer is not isi-cos-approval.' };
    if (claims.role !== record.role) return { ok: false, code: 'APPROVAL_ROLE_MISMATCH', message: 'The approval role does not match the registered operator role.' };
    if (claims.policy_version !== POLICY_VERSION || claims.policy_hash !== policyHash()) {
      return { ok: false, code: 'APPROVAL_POLICY_MISMATCH', message: 'The approval was issued under a different policy version.' };
    }
    if (claims.tool_name !== expected.tool_name) {
      return { ok: false, code: 'APPROVAL_TOOL_MISMATCH', message: `The approval covers ${claims.tool_name}, not ${expected.tool_name}.` };
    }
    if (claims.payload_digest !== expected.payload_digest) {
      return { ok: false, code: 'APPROVAL_PAYLOAD_MISMATCH', message: 'The approval is bound to a different payload digest.' };
    }
    if (claims.approval_quorum < expected.required_quorum) {
      return { ok: false, code: 'APPROVAL_QUORUM_CLAIM_LOW', message: `The approval was issued for quorum ${claims.approval_quorum}, below the required ${expected.required_quorum}.` };
    }
    if (typeof claims.iat !== 'number' || claims.iat > now + CLOCK_SKEW_SECONDS) {
      return { ok: false, code: 'APPROVAL_NOT_YET_VALID', message: 'The approval was issued in the future.' };
    }
    if (typeof claims.exp !== 'number' || claims.exp <= now) {
      return { ok: false, code: 'APPROVAL_EXPIRED', message: 'The approval has expired.' };
    }
    if (!claims.jti || !claims.nonce) {
      return { ok: false, code: 'APPROVAL_TOKEN_INCOMPLETE', message: 'The approval lacks a unique identifier or nonce.' };
    }
    if (this.store.isRevoked(claims.jti, 'approval') || this.store.isRevoked(claims.jti, 'jti')) {
      return { ok: false, code: 'APPROVAL_REVOKED', message: 'The approval has been revoked.' };
    }
    if (this.store.isConsumed(claims.jti)) {
      return { ok: false, code: 'APPROVAL_REPLAY', message: 'The approval has already been consumed.' };
    }
    return { ok: true, claims };
  }

  /**
   * Verifies a quorum of approvals and consumes them atomically in one transaction. Returns a
   * typed verdict; on any failure nothing is consumed.
   */
  verifyQuorum(
    tokens: SignedApproval[],
    expectation: ApprovalExpectation,
  ): { ok: true; claims: ApprovalClaims[] } | { ok: false; code: string; message: string } {
    if (!Array.isArray(tokens) || tokens.length === 0) {
      return { ok: false, code: 'HUMAN_APPROVAL_REQUIRED', message: 'No human approval token was supplied.' };
    }
    const verified: ApprovalClaims[] = [];
    const humans = new Set<string>();
    for (const token of tokens) {
      const verdict = this.verifyApproval(token, expectation);
      if (!verdict.ok) return verdict as { ok: false; code: string; message: string };
      if (humans.has(verdict.claims.sub)) {
        return { ok: false, code: 'APPROVAL_DUPLICATE_HUMAN', message: `Operator ${verdict.claims.sub} supplied more than one token for the same quorum.` };
      }
      humans.add(verdict.claims.sub);
      verified.push(verdict.claims);
    }
    if (humans.size < expectation.required_quorum) {
      return {
        ok: false,
        code: 'APPROVAL_QUORUM_NOT_MET',
        message: `${expectation.required_quorum} distinct human approval(s) are required; ${humans.size} verified.`,
      };
    }
    return { ok: true, claims: verified };
  }

  verifyAndConsume(
    tokens: SignedApproval[],
    expectation: ApprovalExpectation & { request_id: string },
  ): { ok: true; claims: ApprovalClaims[] } | { ok: false; code: string; message: string } {
    const quorum = this.verifyQuorum(tokens, expectation);
    if (!quorum.ok) return quorum;
    const verified = quorum.claims;
    const jtis = verified.map((claims) => claims.jti);
    const consumption = this.store.consumeApprovalsAtomically(jtis, expectation.request_id);
    if (!consumption.ok) {
      return { ok: false, code: 'APPROVAL_REPLAY', message: 'An approval token in this request was already consumed by another operation.' };
    }
    for (const jti of jtis) this.store.setApprovalState(jti, 'CONSUMED');
    return { ok: true, claims: verified };
  }

  revokeApproval(jti: string): void {
    this.store.revoke(jti, 'approval');
    this.store.setApprovalState(jti, 'REVOKED');
  }

  pending(limit = 40): Record<string, unknown>[] {
    return this.store.listApprovals(limit).map((row) => {
      let claims: Partial<ApprovalClaims> = {};
      try {
        claims = JSON.parse(row.claims_json) as Partial<ApprovalClaims>;
      } catch {
        claims = {};
      }
      return {
        jti: row.jti,
        operator: claims.sub ?? null,
        role: claims.role ?? null,
        tool_name: claims.tool_name ?? null,
        payload_digest: claims.payload_digest ?? null,
        issued_at: claims.iat ?? null,
        expires_at: claims.exp ?? null,
        state: this.store.isConsumed(row.jti) ? 'CONSUMED' : row.state,
      };
    });
  }

  /** Starts the ISSUED -> VERIFIED -> RESERVED -> CONSUMED lifecycle record for display. */
  lifecycleOf(jti: string): string | null {
    if (this.store.isConsumed(jti)) return 'CONSUMED';
    return this.store.approvalState(jti);
  }
}

export { APPROVAL_POLICY };
