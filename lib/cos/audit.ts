import { randomUUID, createPublicKey, type KeyObject } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { canonicalJson, sha256Hex } from './canonical';
import { loadOrCreateKeyPair, signBytes, verifyBytes, type KeyPair } from './keys';
import { POLICY_VERSION, policyHash } from './policy';
import { resolveStateDir } from './keys';

/**
 * Cryptographically verifiable audit trail.
 *
 * Every decision, including every denial, quarantine and circuit break, becomes an append-only
 * receipt. The chain hash is:
 *
 *   H_n = SHA-256( canonical(R_n without entry_hash and signature) || H_(n-1) )
 *
 * with H_-1 = 64 zero characters. H_n is signed with the audit signing key (ML-DSA-65). The log
 * is appended with a file sync so a receipt is durable before the broker returns. Checkpoints
 * sign the head at a sequence number, so a rewritten tail is detectable against a stored copy.
 * Independent verification lives in `verifyAuditEntries` and in scripts/isi-cos-audit-verify.mjs.
 */

export const GENESIS_HASH = '0'.repeat(64);
const KNOWN_POLICY_VERSIONS = [POLICY_VERSION];

export interface AuditReceipt {
  sequence: number;
  timestamp: string;
  time_ms: number;
  event_id: string;
  request_id: string;
  agent_id: string;
  role: string;
  tool: string;
  decision: string;
  code: string;
  reason: string;
  stage: string;
  payload_digest: string;
  policy_version: string;
  prev_hash: string;
  entry_hash: string;
  signature: string;
}

export type AuditDecision = 'APPROVE' | 'DENY' | 'QUARANTINE' | 'CIRCUIT_BREAK';

export interface AuditInput {
  agent_id: string;
  role: string;
  tool: string;
  decision: AuditDecision;
  code: string;
  reason: string;
  payload_digest: string;
  request_id?: string;
  stage?: string;
  policy_version?: string;
}

type ReceiptBody = Omit<AuditReceipt, 'entry_hash' | 'signature'>;

export function auditBodyHash(body: ReceiptBody | Omit<AuditReceipt, 'entry_hash' | 'signature'>, prevHash: string): string {
  return sha256Hex(canonicalJson(body) + prevHash);
}

function bodyOf(receipt: AuditReceipt): ReceiptBody {
  const { entry_hash: _entryHash, signature: _signature, ...body } = receipt;
  return body;
}

export interface AuditCheckpoint {
  sequence: number;
  receipt_count: number;
  head_hash: string;
  created_at: string;
  created_ms: number;
  kid: string;
  signature: string;
}

export interface AuditVerification {
  ok: boolean;
  receipt_count: number;
  head_hash: string;
  checks: {
    sequence_integrity: boolean;
    hash_chain_integrity: boolean;
    signature_checks: boolean;
    timestamp_integrity: boolean;
    policy_integrity: boolean;
    checkpoint_checks: boolean;
    tamper_detection: boolean;
  };
  errors: { sequence: number | null; code: string; message: string }[];
}

export class AuditStorageError extends Error {
  readonly code = 'AUDIT_STORAGE_FAILURE';
  constructor(message: string) {
    super(message);
    this.name = 'AuditStorageError';
  }
}

export function verifyAuditEntries(
  entries: AuditReceipt[],
  publicKeyPem: string,
  options: { checkpoints?: AuditCheckpoint[]; kid?: string } = {},
): AuditVerification {
  const errors: AuditVerification['errors'] = [];
  const checks = {
    sequence_integrity: true,
    hash_chain_integrity: true,
    signature_checks: true,
    timestamp_integrity: true,
    policy_integrity: true,
    checkpoint_checks: true,
    tamper_detection: true,
  };

  let publicKey;
  try {
    publicKey = loadPublicKey(publicKeyPem);
  } catch (error) {
    checks.signature_checks = false;
    checks.tamper_detection = false;
    errors.push({ sequence: null, code: 'AUDIT_PUBLIC_KEY_INVALID', message: error instanceof Error ? error.message : 'Public key could not be parsed.' });
    return { ok: false, receipt_count: entries.length, head_hash: GENESIS_HASH, checks, errors };
  }

  let prevHash = GENESIS_HASH;
  let lastTime = -Infinity;
  const seenSequences = new Set<number>();
  const seenEventIds = new Set<string>();
  let lastPolicy = KNOWN_POLICY_VERSIONS[0];

  entries.forEach((entry, index) => {
    const position = Number.isInteger(entry.sequence) ? entry.sequence : null;

    if (position === null || position !== index) {
      checks.sequence_integrity = false;
      errors.push({ sequence: position, code: 'SEQUENCE_GAP', message: `Entry ${index} has sequence ${String(entry.sequence)}; expected ${index}.` });
    }
    if (position !== null && seenSequences.has(position)) {
      checks.sequence_integrity = false;
      errors.push({ sequence: position, code: 'SEQUENCE_DUPLICATE', message: `Sequence ${position} appears more than once.` });
    }
    if (position !== null) seenSequences.add(position);

    if (entry.event_id) {
      if (seenEventIds.has(entry.event_id)) {
        checks.sequence_integrity = false;
        errors.push({ sequence: position, code: 'EVENT_ID_DUPLICATE', message: `Event id ${entry.event_id} appears more than once.` });
      }
      seenEventIds.add(entry.event_id);
    }

    if (entry.prev_hash !== prevHash) {
      checks.hash_chain_integrity = false;
      checks.tamper_detection = false;
      errors.push({ sequence: position, code: 'HASH_LINK_BROKEN', message: `Entry ${position} does not link to the previous entry hash.` });
    }

    let recomputed: string | null = null;
    try {
      recomputed = auditBodyHash(bodyOf(entry), entry.prev_hash);
    } catch (error) {
      checks.tamper_detection = false;
      errors.push({ sequence: position, code: 'ENTRY_NOT_CANONICAL', message: error instanceof Error ? error.message : 'Entry cannot be canonicalised.' });
    }
    if (recomputed !== null && recomputed !== entry.entry_hash) {
      checks.hash_chain_integrity = false;
      checks.tamper_detection = false;
      errors.push({ sequence: position, code: 'ENTRY_HASH_MISMATCH', message: `Entry ${position} was modified; its hash does not match its contents.` });
    }

    let signatureOk = false;
    try {
      if (recomputed !== null) signatureOk = verifyBytes(publicKey, entry.entry_hash, entry.signature);
    } catch {
      signatureOk = false;
    }
    if (!signatureOk) {
      checks.signature_checks = false;
      checks.tamper_detection = false;
      errors.push({ sequence: position, code: 'SIGNATURE_INVALID', message: `Entry ${position} does not carry a valid audit signature.` });
    }

    const parsedTime = Date.parse(entry.timestamp);
    if (!Number.isFinite(parsedTime) || typeof entry.time_ms !== 'number' || Math.abs(parsedTime - entry.time_ms) > 1500) {
      checks.timestamp_integrity = false;
      errors.push({ sequence: position, code: 'TIMESTAMP_INVALID', message: `Entry ${position} has an inconsistent timestamp.` });
    } else if (entry.time_ms < lastTime) {
      checks.timestamp_integrity = false;
      errors.push({ sequence: position, code: 'TIMESTAMP_REVERSED', message: `Entry ${position} is earlier than the entry before it.` });
    }
    if (typeof entry.time_ms === 'number') lastTime = Math.max(lastTime, entry.time_ms);

    if (!KNOWN_POLICY_VERSIONS.includes(entry.policy_version)) {
      checks.policy_integrity = false;
      errors.push({ sequence: position, code: 'POLICY_VERSION_UNKNOWN', message: `Entry ${position} names unknown policy version ${String(entry.policy_version)}.` });
    } else if (entry.policy_version !== lastPolicy) {
      checks.policy_integrity = false;
      errors.push({ sequence: position, code: 'POLICY_VERSION_TRANSITION', message: `Entry ${position} changes policy from ${lastPolicy} to ${entry.policy_version} without a recorded signed transition.` });
      lastPolicy = entry.policy_version;
    }

    prevHash = entry.entry_hash;
  });

  const checkpoints = options.checkpoints ?? [];
  if (checkpoints.length === 0) {
    checks.checkpoint_checks = true;
  } else {
    for (const checkpoint of checkpoints) {
      const target = entries[checkpoint.sequence];
      if (!target) {
        checks.checkpoint_checks = false;
        errors.push({ sequence: checkpoint.sequence, code: 'CHECKPOINT_SEQUENCE_MISSING', message: `Checkpoint names sequence ${checkpoint.sequence}, which is not in the log.` });
        continue;
      }
      if (target.entry_hash !== checkpoint.head_hash) {
        checks.checkpoint_checks = false;
        checks.tamper_detection = false;
        errors.push({ sequence: checkpoint.sequence, code: 'CHECKPOINT_HEAD_MISMATCH', message: 'The chain head differs from the signed checkpoint; the log was rewritten.' });
      }
      const { signature, ...body } = checkpoint;
      if (!verifyBytes(publicKey, canonicalJson(body), signature)) {
        checks.checkpoint_checks = false;
        checks.tamper_detection = false;
        errors.push({ sequence: checkpoint.sequence, code: 'CHECKPOINT_SIGNATURE_INVALID', message: 'A checkpoint signature does not verify.' });
      }
    }
  }

  const ok =
    checks.sequence_integrity &&
    checks.hash_chain_integrity &&
    checks.signature_checks &&
    checks.timestamp_integrity &&
    checks.policy_integrity &&
    checks.checkpoint_checks &&
    checks.tamper_detection &&
    errors.length === 0;

  return {
    ok,
    receipt_count: entries.length,
    head_hash: entries.length > 0 ? entries[entries.length - 1].entry_hash : GENESIS_HASH,
    checks,
    errors,
  };
}

function loadPublicKey(publicPem: string): KeyObject {
  const key = createPublicKey(publicPem);
  if (key.asymmetricKeyType !== 'ml-dsa-65') throw new Error('Audit verification requires an ML-DSA-65 public key.');
  return key;
}

export class AuditLog {
  readonly dir: string;
  readonly logPath: string;
  readonly checkpointsPath: string;
  readonly keyPair: KeyPair;
  private entries: AuditReceipt[] = [];
  private extraCheckpoints: AuditCheckpoint[] = [];
  private readonly memoryOnly: boolean;

  constructor(stateDir?: string, options: { memoryOnly?: boolean } = {}) {
    this.dir = resolveStateDir(stateDir);
    this.memoryOnly = options.memoryOnly === true;
    this.logPath = path.join(this.dir, 'audit', 'receipts.log');
    this.checkpointsPath = path.join(this.dir, 'audit', 'checkpoints.log');
    this.keyPair = loadOrCreateKeyPair('audit-signing', 'ml-dsa-65', this.dir);
    if (!this.memoryOnly) {
      fs.mkdirSync(path.dirname(this.logPath), { recursive: true, mode: 0o700 });
      this.load();
    }
  }

  private load(): void {
    if (!fs.existsSync(this.logPath)) return;
    const raw = fs.readFileSync(this.logPath, 'utf8');
    const lines = raw.split('\n').filter((line) => line.trim().length > 0);
    for (const line of lines) {
      let parsed: AuditReceipt;
      try {
        parsed = JSON.parse(line) as AuditReceipt;
      } catch {
        throw new AuditStorageError('The audit log contains a line that is not JSON; refusing to append to a corrupt chain.');
      }
      this.entries.push(parsed);
    }
    if (fs.existsSync(this.checkpointsPath)) {
      const checkpointLines = fs.readFileSync(this.checkpointsPath, 'utf8').split('\n').filter((line) => line.trim().length > 0);
      for (const line of checkpointLines) {
        try {
          this.extraCheckpoints.push(JSON.parse(line) as AuditCheckpoint);
        } catch {
          throw new AuditStorageError('The checkpoint file contains a line that is not JSON.');
        }
      }
    }
  }

  get count(): number {
    return this.entries.length;
  }

  get headHash(): string {
    return this.entries.length > 0 ? this.entries[this.entries.length - 1].entry_hash : GENESIS_HASH;
  }

  get lastTimestamp(): number {
    return this.entries.length > 0 ? this.entries[this.entries.length - 1].time_ms : 0;
  }

  list(): AuditReceipt[] {
    return [...this.entries];
  }

  tail(limit = 20): AuditReceipt[] {
    return this.entries.slice(-Math.max(1, limit));
  }

  checkpoints(): AuditCheckpoint[] {
    return [...this.extraCheckpoints];
  }

  private durableAppend(file: string, line: string): void {
    if (this.memoryOnly) return;
    let descriptor: number | null = null;
    try {
      descriptor = fs.openSync(file, 'a', 0o600);
      fs.writeSync(descriptor, line, null, 'utf8');
      fs.fsyncSync(descriptor);
    } catch (error) {
      throw new AuditStorageError(error instanceof Error ? `Audit storage write failed: ${error.message}` : 'Audit storage write failed.');
    } finally {
      if (descriptor !== null) {
        try {
          fs.closeSync(descriptor);
        } catch {
          // The descriptor is already gone; the failed write has been reported above.
        }
      }
    }
  }

  append(input: AuditInput): AuditReceipt {
    const sequence = this.entries.length;
    const prevHash = this.headHash;
    const now = Math.max(Date.now(), this.lastTimestamp);
    const body: ReceiptBody = {
      sequence,
      timestamp: new Date(now).toISOString(),
      time_ms: now,
      event_id: `evt_${randomUUID()}`,
      request_id: input.request_id ?? '',
      agent_id: input.agent_id,
      role: input.role,
      tool: input.tool,
      decision: input.decision,
      code: input.code,
      reason: input.reason,
      stage: input.stage ?? 'decision',
      payload_digest: input.payload_digest,
      policy_version: input.policy_version ?? POLICY_VERSION,
      prev_hash: prevHash,
    };
    let entryHash: string;
    try {
      entryHash = auditBodyHash(body, prevHash);
    } catch (error) {
      throw new AuditStorageError(error instanceof Error ? `Audit entry cannot be hashed: ${error.message}` : 'Audit entry cannot be hashed.');
    }
    const signature = signBytes(this.keyPair.privateKey, entryHash);
    const receipt: AuditReceipt = { ...body, entry_hash: entryHash, signature };

    this.durableAppend(this.logPath, `${JSON.stringify(receipt)}\n`);
    this.entries.push(receipt);
    return receipt;
  }

  /** Verifies the live chain against the audit public key and every stored checkpoint. */
  verify(): AuditVerification {
    return verifyAuditEntries(this.entries, this.keyPair.publicPem, { checkpoints: this.extraCheckpoints, kid: this.keyPair.kid });
  }

  static verify(entries: AuditReceipt[], publicKeyPem: string, checkpoints?: AuditCheckpoint[]): AuditVerification {
    return verifyAuditEntries(entries, publicKeyPem, { checkpoints });
  }

  checkpoint(): AuditCheckpoint {
    const body = {
      sequence: this.entries.length - 1,
      receipt_count: this.entries.length,
      head_hash: this.headHash,
      created_at: new Date().toISOString(),
      created_ms: Math.max(Date.now(), this.lastTimestamp),
      kid: this.keyPair.kid,
    };
    const checkpoint: AuditCheckpoint = { ...body, signature: signBytes(this.keyPair.privateKey, canonicalJson(body)) };
    this.durableAppend(this.checkpointsPath, `${JSON.stringify(checkpoint)}\n`);
    this.extraCheckpoints.push(checkpoint);
    return checkpoint;
  }

  publicPem(): string {
    return this.keyPair.publicPem;
  }

  kid(): string {
    return this.keyPair.kid;
  }

  policyHash(): string {
    return policyHash();
  }
}
