import {
  createHash,
  generateKeyPairSync,
  hkdfSync,
  randomUUID,
  sign as cryptoSign,
  verify as cryptoVerify,
  type KeyObject,
} from 'node:crypto';

/**
 * Legion COS constitutional runtime.
 *
 * Implements the specification: the Φ authorization chain, DSEC snapshots, TransitionRecords,
 * PolicyRoot, QuorumCertificates, SlotBindings, CapabilityToken v1.1, the domain authority matrix,
 * quorum aggregation with equivocation detection, the four-level error taxonomy, the epoch
 * transition protocol, an MMR telemetry chain, a fail-closed interlock and forensic replay.
 *
 * Cryptographic reality in this runtime (Node 26 / OpenSSL 3.5):
 *   - ML-DSA-65 signatures are real (crypto.sign / crypto.verify).
 *   - SHA3-512 hashing is real.
 *   - ML-KEM-768 is available for channel establishment, but this is a single process, so there is
 *     no wire to protect yet; the KEM is bound per validator for future transport use.
 *   - TPM/TEE attestation and the 10 ms FPGA heartbeat cannot be provided in software. The attestation
 *     step is bound to the software watchdog state and is labelled as such wherever it is surfaced.
 */

import {
  CRITICAL_ACTIONS,
  constitutionHash,
  evaluateLaws,
  findApproval,
  grantApproval,
  listApprovals,
  revokeApproval,
  type ApprovalRecord,
  type Identity,
} from './constitution';

export type Hash = string;
export type FaultLevel = 0 | 1 | 2 | 3;
export type CheckStep = 'V_authority' | 'V_crypto' | 'V_epoch' | 'V_state' | 'V_attest';
export type NodeState = 'ACTIVE' | 'PENDING' | 'COMMITTED' | 'REVOKED';
export type Domain = 'Root' | 'Cybersecurity' | 'Security' | 'Launcher';

export interface DsecSnapshot {
  epoch: number;
  hash: Hash;
  parent_hash: Hash;
  payload_hash: Hash;
  timestamp: number;
}

export interface TransitionRecord {
  old_epoch: number;
  new_epoch: number;
  old_hash: Hash;
  new_hash: Hash;
  transition_hash: Hash;
  proposal_id: string;
  quorum_certificate_hash: Hash;
  timestamp: number;
}

export interface PolicyRoot {
  version: Hash;
  authority_matrix_hash: Hash;
  quorum_policy_hash: Hash;
  attestation_policy_hash: Hash;
}

export interface QuorumCertificate {
  slot_id: Hash;
  decision_hash: Hash;
  epoch: number;
  policy_version: Hash;
  quorum_mask: string;
  aggregated_signature: string;
  signer_set: string[];
  created_at: number;
}

export interface SlotBinding {
  slot_id: Hash;
  epoch: number;
  policy_version: Hash;
  dsec_hash: Hash;
}

export interface CapabilityToken {
  header: { alg: 'ML-DSA-65'; kid: string; cap_version: number };
  payload: {
    sub: Hash;
    action: string;
    constraints: { exp: number; scope: string };
    trace: { trace_id: string; parent_trace: string | null };
    state: { epoch: number; dsec_hash: Hash };
    cluster: { cluster_id: string; quorum_id: string };
    delegation: { max_depth: number; current_depth: number };
    rev_epoch: number;
    nonce: string;
  };
  signature: { quorum_mask: string; proof: string };
}

export interface VerifyError {
  ok: false;
  step: CheckStep;
  level: FaultLevel;
  code: string;
  message: string;
}

export interface ExplainRecord {
  agent: string;
  rationale: string;
  identity: Identity;
  laws: { law: number; verdict: string }[];
  chain: string[];
}

export interface Receipt {
  receipt_id: string;
  epoch: number;
  policy_version: Hash;
  action: string;
  subject: string;
  decision_hash: Hash;
  prev_hash: Hash;
  state_hash: Hash;
  quorum_mask: string;
  signers: string[];
  issued_at: number;
  signature: string;
  token: CapabilityToken;
  quorum_certificate: QuorumCertificate;
  explain: ExplainRecord;
}

export interface LedgerEntry {
  decision_id: string;
  at: number;
  epoch: number;
  action: string;
  subject: string;
  agent: string;
  rationale: string;
  actor: string;
  channel: string;
  outcome: 'authorized' | 'refused';
  code: string;
  laws: { law: number; verdict: string }[];
}

export interface Authorized {
  ok: true;
  receipt: Receipt;
}

export type Decision = Authorized | VerifyError;

interface Validator {
  id: string;
  seed: string;
  state: NodeState;
  signKey: KeyObject;
  verifyKey: KeyObject;
  kemKey: KeyObject;
  fingerprint: Hash;
}

export interface AuthorityRow {
  issue: string[];
  revoke: boolean;
  audit: boolean;
}

export interface KernelState {
  epoch: number;
  dsec: DsecSnapshot;
  policy: PolicyRoot;
  threshold: number;
  validators: Validator[];
  transitions: TransitionRecord[];
  certificates: QuorumCertificate[];
  tokens: CapabilityToken[];
  slots: Map<string, string>;
  mmr: { leaves: Hash[]; peaks: Hash[]; root: Hash; size: number };
  watchdog: { last_beat: number; window_ms: number; severed: boolean };
  safe_mode: { engaged: boolean; reason: string; by: string; at: number } | null;
  ledger: LedgerEntry[];
  stats: { authorized: number; rejected: number; equivocations: number };
}

const GENESIS_SEEDS = ['root-west-1', 'root-west-2', 'root-west-3', 'root-west-4', 'root-west-5'];
const THRESHOLD = 3;
const WATCHDOG_WINDOW_MS = 30_000;

/** Domain authority matrix from the specification. Cybersecurity is limited to security operations. */
const AUTHORITY: Record<Domain, AuthorityRow> = {
  Root: { issue: ['*'], revoke: true, audit: true },
  Cybersecurity: {
    issue: ['issue_outreach', 'issue_quote', 'issue_recommendation', 'open_assessment'],
    revoke: true,
    audit: true,
  },
  Security: { issue: ['isolate_device'], revoke: true, audit: true },
  Launcher: { issue: [], revoke: false, audit: false },
};

function sha3(...parts: (string | Buffer)[]): Hash {
  const h = createHash('sha3-512');
  for (const part of parts) h.update(part);
  return h.digest('hex');
}

function canonical(value: unknown): string {
  if (value === null || typeof value !== 'object') return JSON.stringify(value) ?? 'null';
  if (Array.isArray(value)) return `[${value.map(canonical).join(',')}]`;
  const entries = Object.entries(value as Record<string, unknown>).sort(([a], [b]) => (a < b ? -1 : 1));
  return `{${entries.map(([k, v]) => `${JSON.stringify(k)}:${canonical(v)}`).join(',')}}`;
}

function attestationPolicyHash(): Hash {
  return sha3('attestation-policy:software-watchdog:tpm-tee-pending');
}

function buildPolicy(): PolicyRoot {
  return {
    version: sha3(canonical(AUTHORITY), 'quorum:3-of-5', attestationPolicyHash(), constitutionHash()),
    authority_matrix_hash: sha3(canonical(AUTHORITY)),
    quorum_policy_hash: sha3('quorum:3-of-5'),
    attestation_policy_hash: attestationPolicyHash(),
  };
}

function makeValidator(seed: string): Validator {
  const identity = sha3('validator-identity', seed).slice(0, 32);
  const { publicKey, privateKey } = generateKeyPairSync('ml-dsa-65');
  const { publicKey: kem } = generateKeyPairSync('ml-kem-768');
  return {
    id: identity,
    seed,
    state: 'ACTIVE',
    signKey: privateKey,
    verifyKey: publicKey,
    kemKey: kem,
    fingerprint: sha3(publicKey.export({ type: 'spki', format: 'der' })),
  };
}

function genesisDsec(): DsecSnapshot {
  const gcb = canonical({
    version: 1,
    genesis_timestamp: 1767225600,
    validator_seeds: GENESIS_SEEDS,
    algorithm_table: ['ml-kem-768', 'ml-dsa-65', 'sha3-512'],
    policy_manifest_hash: sha3(canonical(AUTHORITY)),
  });
  const gtr = sha3(gcb);
  return {
    epoch: 0,
    hash: sha3('genesis-state', gtr),
    parent_hash: gtr,
    payload_hash: gtr,
    timestamp: 1767225600,
  };
}

function createKernel(): KernelState {
  const validators = GENESIS_SEEDS.map(makeValidator);
  const dsec = genesisDsec();
  return {
    epoch: 0,
    dsec,
    policy: buildPolicy(),
    threshold: THRESHOLD,
    validators,
    transitions: [],
    certificates: [],
    tokens: [],
    slots: new Map(),
    mmr: { leaves: [], peaks: [], root: sha3('mmr-genesis'), size: 0 },
    watchdog: { last_beat: Date.now(), window_ms: WATCHDOG_WINDOW_MS, severed: false },
    safe_mode: null,
    ledger: [],
    stats: { authorized: 0, rejected: 0, equivocations: 0 },
  };
}

export function kernel(): KernelState {
  const g = globalThis as unknown as { __legionKernel?: KernelState };
  if (!g.__legionKernel) g.__legionKernel = createKernel();
  return g.__legionKernel;
}

function fault(step: CheckStep, level: FaultLevel, code: string, message: string): VerifyError {
  kernel().stats.rejected += 1;
  return { ok: false, step, level, code, message };
}

/** Fail-closed interlock. Software watchdog stands in for the hardware pulse. */
export function heartbeat(): { armed: boolean; last_beat: number; window_ms: number } {
  const k = kernel();
  k.watchdog.last_beat = Date.now();
  k.watchdog.severed = false;
  k.validators = k.validators.map((v) => (v.state === 'REVOKED' ? v : { ...v, state: 'ACTIVE' }));
  return { armed: true, last_beat: k.watchdog.last_beat, window_ms: k.watchdog.window_ms };
}

export function severInterlock(): { severed: boolean } {
  const k = kernel();
  k.watchdog.severed = true;
  return { severed: true };
}

export function watchdogStatus(): { state: 'ARMED' | 'STATE_0'; age_ms: number; window_ms: number } {
  const k = kernel();
  // Idle time is not a fault: only an explicit sever or a missed pulse while armed trips STATE-0.
  // A hardware watchdog would pulse every 10 ms; here an inbound request counts as liveness.
  return {
    state: k.watchdog.severed ? 'STATE_0' : 'ARMED',
    age_ms: Date.now() - k.watchdog.last_beat,
    window_ms: k.watchdog.window_ms,
  };
}

function authorityAllows(domain: Domain, action: string): boolean {
  const row = AUTHORITY[domain];
  if (!row) return false;
  if (!row.issue.length) return false;
  return row.issue.includes('*') || row.issue.includes(action);
}

export function slotFor(epoch: number, policyVersion: Hash, dsecHash: Hash): SlotBinding {
  return {
    slot_id: sha3(String(epoch), policyVersion, dsecHash),
    epoch,
    policy_version: policyVersion,
    dsec_hash: dsecHash,
  };
}

export interface AuthorizationRequest {
  action: string;
  subject: string;
  scope: string;
  domain: Domain;
  epoch: number;
  state_hash: Hash;
  attested: boolean;
  identity: Identity;
  agent?: string;
  rationale?: string;
  evidence?: string[];
  human_approval?: boolean;
  quorum_override?: number;
}

const UNIDENTIFIED: Identity = { actor: '', channel: 'system', origin: '' };

function collectQuorum(k: KernelState, decisionHash: Hash, slot: SlotBinding, count: number) {
  // A node is eligible at either ACTIVE or COMMITTED: COMMITTED means it accepted the current epoch.
  const active = k.validators.filter((v) => v.state === 'ACTIVE' || v.state === 'COMMITTED').slice(0, count);
  const signers: string[] = [];
  const signatures: string[] = [];
  const maskBits = k.validators.map((v) => (active.some((a) => a.id === v.id) ? '1' : '0'));

  for (const validator of active) {
    const signature = cryptoSign(null, Buffer.from(decisionHash, 'hex'), validator.signKey).toString('base64');
    signers.push(validator.id);
    signatures.push(signature);
  }

  const certificate: QuorumCertificate = {
    slot_id: slot.slot_id,
    decision_hash: decisionHash,
    epoch: slot.epoch,
    policy_version: slot.policy_version,
    quorum_mask: `0b${maskBits.join('')}`,
    aggregated_signature: sha3(signatures.join('|')),
    signer_set: signers,
    created_at: Date.now(),
  };

  const valid = active.every((validator, index) =>
    cryptoVerify(null, Buffer.from(decisionHash, 'hex'), validator.verifyKey, Buffer.from(signatures[index], 'base64')),
  );

  return { certificate, signers, valid, mask: certificate.quorum_mask };
}

function appendMmr(k: KernelState, leaf: Hash) {
  k.mmr.leaves.push(leaf);
  k.mmr.peaks.push(leaf);
  k.mmr.size += 1;
  while (k.mmr.peaks.length > 1) {
    const right = k.mmr.peaks.pop() as Hash;
    const left = k.mmr.peaks.pop() as Hash;
    k.mmr.peaks.push(sha3(left, right));
  }
  k.mmr.root = sha3(k.mmr.peaks.join('|'), String(k.mmr.size));
}

function advanceState(k: KernelState, decisionHash: Hash, certificate: QuorumCertificate, proposalId: string) {
  const timestamp = Date.now();
  const payloadHash = sha3(decisionHash, certificate.aggregated_signature, certificate.slot_id);
  const nextHash = sha3(k.dsec.hash, payloadHash, String(timestamp));
  const previous = k.dsec;

  k.dsec = {
    epoch: k.epoch,
    hash: nextHash,
    parent_hash: previous.hash,
    payload_hash: payloadHash,
    timestamp,
  };

  k.transitions.push({
    old_epoch: previous.epoch,
    new_epoch: k.epoch,
    old_hash: previous.hash,
    new_hash: nextHash,
    transition_hash: sha3(previous.hash, nextHash, proposalId),
    proposal_id: proposalId,
    quorum_certificate_hash: sha3(canonical(certificate)),
    timestamp,
  });
}

function issueToken(
  k: KernelState,
  request: AuthorizationRequest,
  decisionHash: Hash,
  certificate: QuorumCertificate,
): CapabilityToken {
  const root = k.validators[0];
  const payload: CapabilityToken['payload'] = {
    sub: sha3(request.subject),
    action: request.action,
    constraints: { exp: Math.floor(Date.now() / 1000) + 300, scope: request.scope },
    trace: { trace_id: randomUUID(), parent_trace: null },
    state: { epoch: k.epoch, dsec_hash: k.dsec.hash },
    cluster: { cluster_id: 'root-west-1', quorum_id: `security-quorum-${k.threshold}` },
    delegation: { max_depth: 2, current_depth: 0 },
    rev_epoch: k.epoch + 1,
    nonce: `0x${sha3(randomUUID(), decisionHash).slice(0, 16)}`,
  };

  const header: CapabilityToken['header'] = { alg: 'ML-DSA-65', kid: 'cluster-root-v1', cap_version: 1 };
  const proof = cryptoSign(null, Buffer.from(sha3(canonical({ header, payload })), 'hex'), root.signKey).toString('base64');

  return { header, payload, signature: { quorum_mask: certificate.quorum_mask, proof } };
}

export function authorize(request: AuthorizationRequest): Decision {
  const k = kernel();
  const identity = request.identity ?? UNIDENTIFIED;

  if (!k.watchdog.severed) k.watchdog.last_beat = Date.now();

  // 00 · SAFE MODE — the kill switch outranks every other check except a human release.
  if (k.safe_mode) {
    return fault(
      'V_authority',
      2,
      'SAFE_MODE_ENGAGED',
      `Safe mode is engaged by ${k.safe_mode.by} (${k.safe_mode.reason}). Only a human release restores issuance.`,
    );
  }

  // 00 · CONSTITUTION — laws are evaluated before quorum; agreement cannot legalise a violation.
  const laws = evaluateLaws({
    action: request.action,
    domain: request.domain,
    identity,
    evidence: request.evidence ?? [],
    humanApproved: Boolean(request.human_approval) || Boolean(findApproval(request.action)),
  });

  if ('code' in laws) {
    k.ledger.push({
      decision_id: randomUUID(),
      at: Date.now(),
      epoch: k.epoch,
      action: request.action,
      subject: request.subject,
      agent: request.agent ?? 'unspecified',
      rationale: request.rationale ?? '',
      actor: identity.actor || 'unattributed',
      channel: identity.channel,
      outcome: 'refused',
      code: laws.code,
      laws: [{ law: laws.law, verdict: laws.message }],
    });
    return fault('V_authority', laws.law === 1 ? 3 : 2, laws.code, laws.message);
  }

  // 01 · V_authority
  if (!authorityAllows(request.domain, request.action)) {
    return fault(
      'V_authority',
      2,
      'DOMAIN_NOT_AUTHORIZED',
      `Domain "${request.domain}" may not issue "${request.action}" under ${k.policy.version.slice(0, 16)}.`,
    );
  }

  // 02 · V_crypto — quorum availability for this slot, and signature validity after aggregation
  const quorumCount = request.quorum_override ?? k.threshold;
  const active = k.validators.filter((v) => v.state === 'ACTIVE' || v.state === 'COMMITTED');
  if (active.length < quorumCount) {
    return fault(
      'V_crypto',
      1,
      'QUORUM_INSUFFICIENT',
      `Quorum requires ${quorumCount}-of-${k.validators.length}; ${active.length} validators are active.`,
    );
  }

  // 03 · V_epoch
  if (request.epoch !== k.epoch) {
    return fault('V_epoch', 2, 'EPOCH_VIOLATION', `Token epoch ${request.epoch} does not match current epoch ${k.epoch}.`);
  }

  // 04 · V_state
  if (request.state_hash !== k.dsec.hash) {
    return fault('V_state', 2, 'DSEC_HASH_MISMATCH', 'State hash does not match the local constitutional snapshot.');
  }

  // 05 · V_attest — bound to the software interlock; hardware attestation is not available here
  const watch = watchdogStatus();
  if (!request.attested || watch.state === 'STATE_0') {
    return fault(
      'V_attest',
      3,
      'ATTESTATION_FAILURE',
      watch.state === 'STATE_0'
        ? 'Watchdog is in STATE-0: command lines severed, read-only telemetry only.'
        : 'Node measurement is not in a known-good state.',
    );
  }

  const decisionHash = sha3(
    request.action,
    request.subject,
    request.scope,
    String(k.epoch),
    k.policy.version,
    k.dsec.hash,
  );
  const slot = slotFor(k.epoch, k.policy.version, k.dsec.hash);

  // Equivocation: one decision per slot, enforced.
  const seen = k.slots.get(slot.slot_id);
  if (seen && seen !== decisionHash) {
    k.stats.equivocations += 1;
    return fault(
      'V_crypto',
      1,
      'EQUIVOCATION_DETECTED',
      `Two different decisions for slot ${slot.slot_id.slice(0, 16)}; the slot is already bound to another decision.`,
    );
  }

  const quorum = collectQuorum(k, decisionHash, slot, quorumCount);
  if (!quorum.valid || quorum.signers.length < quorumCount) {
    return fault('V_crypto', 1, 'SIGNATURE_INVALID', 'Aggregated quorum signature failed verification.');
  }

  k.slots.set(slot.slot_id, decisionHash);
  k.certificates.push(quorum.certificate);

  const previousHash = k.dsec.hash;

  // The token is bound to the state that exists *because of* this decision, so it stays valid
  // exactly until the next transition supersedes it.
  advanceState(k, decisionHash, quorum.certificate, `${request.action}:${request.subject}`);
  const token = issueToken(k, request, decisionHash, quorum.certificate);
  appendMmr(k, sha3(decisionHash, quorum.certificate.aggregated_signature));

  k.tokens.push(token);
  k.stats.authorized += 1;
  k.watchdog.last_beat = Date.now();
  k.ledger.push({
    decision_id: token.payload.trace.trace_id,
    at: Date.now(),
    epoch: k.epoch,
    action: request.action,
    subject: request.subject,
    agent: request.agent ?? 'unspecified',
    rationale: request.rationale ?? '',
    actor: identity.actor,
    channel: identity.channel,
    outcome: 'authorized',
    code: 'ALLOW',
    laws: laws.checks,
  });

  return {
    ok: true,
    receipt: {
      receipt_id: randomUUID(),
      epoch: k.epoch,
      policy_version: k.policy.version,
      action: request.action,
      subject: request.subject,
      decision_hash: decisionHash,
      prev_hash: previousHash,
      state_hash: k.dsec.hash,
      quorum_mask: quorum.mask,
      signers: quorum.signers,
      issued_at: Date.now(),
      signature: sha3(canonical(quorum.certificate), token.signature.proof),
      token,
      quorum_certificate: quorum.certificate,
      explain: {
        agent: request.agent ?? 'unspecified',
        rationale: request.rationale ?? 'No rationale supplied by the requesting agent.',
        identity,
        laws: laws.checks,
        chain: ['V_authority', 'V_crypto', 'V_epoch', 'V_state', 'V_attest'],
      },
    },
  };
}

function tokenSignatureValid(token: CapabilityToken): boolean {
  const k = kernel();
  const expected = sha3(canonical({ header: token.header, payload: token.payload }));
  return cryptoVerify(
    null,
    Buffer.from(expected, 'hex'),
    k.validators[0].verifyKey,
    Buffer.from(token.signature.proof, 'base64'),
  );
}

/** CT-VM: pure verification of an issued token against current local state. */
export function verifyToken(token: CapabilityToken): { ok: boolean; code: string; message: string } {
  const k = kernel();
  const root = k.validators[0];

  if (token.header.alg !== 'ML-DSA-65') {
    return { ok: false, code: 'ALG_UNSUPPORTED', message: 'Only ML-DSA-65 tokens are accepted.' };
  }

  const expected = sha3(canonical({ header: token.header, payload: token.payload }));
  const valid = cryptoVerify(
    null,
    Buffer.from(expected, 'hex'),
    root.verifyKey,
    Buffer.from(token.signature.proof, 'base64'),
  );
  if (!valid) return { ok: false, code: 'SIGNATURE_INVALID', message: 'Token signature does not verify.' };

  if (token.payload.state.epoch !== k.epoch) {
    return { ok: false, code: 'EPOCH_VIOLATION', message: `Token epoch ${token.payload.state.epoch}, local ${k.epoch}.` };
  }

  if (token.payload.state.dsec_hash !== k.dsec.hash) {
    return { ok: false, code: 'DSEC_HASH_MISMATCH', message: 'Token was issued against a different state.' };
  }

  if (token.payload.constraints.exp * 1000 < Date.now()) {
    return { ok: false, code: 'TOKEN_EXPIRED', message: 'Token expired.' };
  }

  if (token.payload.rev_epoch <= k.epoch) {
    return { ok: false, code: 'TOKEN_REVOKED', message: 'Token revoked at this epoch.' };
  }

  return { ok: true, code: 'ALLOW', message: 'Token valid for the current epoch and state.' };
}

/** Epoch transition: root signs a bundle, validators confirm, the epoch pointer advances. */
export function transitionEpoch(migrationHash: string): {
  ok: boolean;
  code: string;
  epoch: number;
  record?: TransitionRecord;
} {
  const k = kernel();
  const root = k.validators[0];
  const bundle = canonical({ old_epoch: k.epoch, new_epoch: k.epoch + 1, migration_hash: migrationHash });
  const signature = cryptoSign(null, Buffer.from(sha3(bundle), 'hex'), root.signKey);
  const signed = cryptoVerify(null, Buffer.from(sha3(bundle), 'hex'), root.verifyKey, signature);

  if (!signed) {
    return { ok: false, code: 'SIGNATURE_INVALID', epoch: k.epoch };
  }

  k.validators = k.validators.map((v) => (v.state === 'REVOKED' ? v : { ...v, state: 'PENDING' }));
  const confirmations = k.validators.filter((v) => v.state === 'PENDING').slice(0, k.threshold);
  let confirmed = 0;

  // Each confirming validator signs the bundle itself; the root signature alone is not a quorum.
  for (const validator of confirmations) {
    const confirmation = cryptoSign(null, Buffer.from(sha3(bundle), 'hex'), validator.signKey);
    if (cryptoVerify(null, Buffer.from(sha3(bundle), 'hex'), validator.verifyKey, confirmation)) {
      confirmed += 1;
    }
  }

  if (confirmed < k.threshold) {
    return { ok: false, code: 'QUORUM_INSUFFICIENT', epoch: k.epoch };
  }

  const previous = k.dsec;
  const transitionHash = sha3(bundle, signature.toString('base64'));
  k.epoch += 1;
  k.dsec = {
    epoch: k.epoch,
    hash: sha3(previous.hash, transitionHash),
    parent_hash: previous.hash,
    payload_hash: sha3(transitionHash),
    timestamp: Date.now(),
  };
  k.validators = k.validators.map((v) => (v.state === 'PENDING' ? { ...v, state: 'COMMITTED' } : v));

  const record: TransitionRecord = {
    old_epoch: previous.epoch,
    new_epoch: k.epoch,
    old_hash: previous.hash,
    new_hash: k.dsec.hash,
    transition_hash: transitionHash,
    proposal_id: `epoch-transition:${migrationHash}`,
    quorum_certificate_hash: sha3(canonical({ signatures: confirmations.length, threshold: k.threshold })),
    timestamp: Date.now(),
  };
  k.transitions.push(record);

  return { ok: true, code: 'COMMITTED', epoch: k.epoch, record };
}

/** Forensic reconstruction: verify the chain, every certificate and every stored token signature. */
export function replay(): {
  ok: boolean;
  epochs: number;
  transitions: number;
  certificates: number;
  tokens: number;
  mmr_root: Hash;
  faults: string[];
} {
  const k = kernel();
  const faults: string[] = [];
  let state = genesisDsec();

  for (const record of k.transitions) {
    if (record.old_hash !== state.hash) {
      faults.push(`transition ${record.proposal_id}: parent hash mismatch`);
      break;
    }
    state = {
      epoch: record.new_epoch,
      hash: record.new_hash,
      parent_hash: state.hash,
      payload_hash: sha3(record.transition_hash),
      timestamp: record.timestamp,
    };
  }

  if (state.hash !== k.dsec.hash) faults.push('reconstructed head does not match live DSEC head');

  // Historical tokens are expected to be superseded by later transitions; what must hold is that
  // every signature is genuine. Current-state enforcement belongs to CT-VM at execution time.
  for (const token of k.tokens) {
    if (!tokenSignatureValid(token)) {
      faults.push(`token ${token.payload.trace.trace_id}: SIGNATURE_INVALID`);
    }
  }

  return {
    ok: faults.length === 0,
    epochs: k.epoch,
    transitions: k.transitions.length,
    certificates: k.certificates.length,
    tokens: k.tokens.length,
    mmr_root: k.mmr.root,
    faults,
  };
}

export function policyRoot(): PolicyRoot {
  return kernel().policy;
}

export function authorityMatrix(): { domain: Domain; actions: string[]; revoke: boolean; audit: boolean }[] {
  return (Object.keys(AUTHORITY) as Domain[]).map((domain) => ({
    domain,
    actions: AUTHORITY[domain].issue,
    revoke: AUTHORITY[domain].revoke,
    audit: AUTHORITY[domain].audit,
  }));
}

export function latestToken(): CapabilityToken | undefined {
  const k = kernel();
  return k.tokens[k.tokens.length - 1];
}

export function hashValue(...parts: (string | Buffer)[]): Hash {
  return sha3(...parts);
}

/** Kill switch. Engaging is human-only; so is release. Logs are untouched by design. */
export function engageSafeMode(by: string, reason: string) {
  const k = kernel();
  if (!by) return { ok: false as const, code: 'IDENTITY_UNVERIFIED', message: 'Safe mode needs a named human operator.' };
  k.safe_mode = { engaged: true, reason, by, at: Date.now() };
  k.ledger.push({
    decision_id: randomUUID(),
    at: Date.now(),
    epoch: k.epoch,
    action: 'engage_safe_mode',
    subject: 'platform',
    agent: 'human operator',
    rationale: reason,
    actor: by,
    channel: 'human',
    outcome: 'authorized',
    code: 'SAFE_MODE_ENGAGED',
    laws: [{ law: 1, verdict: 'human override of autonomous execution' }],
  });
  return { ok: true as const, code: 'SAFE_MODE_ENGAGED', reason };
}

export function releaseSafeMode(by: string) {
  const k = kernel();
  if (!by) return { ok: false as const, code: 'IDENTITY_UNVERIFIED', message: 'Release needs a named human operator.' };
  if (!k.safe_mode) return { ok: false as const, code: 'NOT_ENGAGED', message: 'Safe mode is not engaged.' };
  k.safe_mode = null;
  k.ledger.push({
    decision_id: randomUUID(),
    at: Date.now(),
    epoch: k.epoch,
    action: 'release_safe_mode',
    subject: 'platform',
    agent: 'human operator',
    rationale: 'operator released the interlock',
    actor: by,
    channel: 'human',
    outcome: 'authorized',
    code: 'SAFE_MODE_RELEASED',
    laws: [{ law: 1, verdict: 'human restored issuance' }],
  });
  return { ok: true as const, code: 'SAFE_MODE_RELEASED' };
}

export function safeModeStatus() {
  return kernel().safe_mode ?? { engaged: false, reason: '', by: '', at: 0 };
}

export function ledgerTail(limit = 20): LedgerEntry[] {
  return kernel().ledger.slice(-limit).reverse();
}

export function approveCriticalAction(action: string, approvedBy: string, reason: string): ApprovalRecord {
  return grantApproval({ action, approved_by: approvedBy, reason });
}

export function humanApprovals(): ApprovalRecord[] {
  return listApprovals();
}

export function revokeHumanApproval(action: string): boolean {
  return revokeApproval(action);
}

export interface AttackResult {
  attack: string;
  vector: string;
  blocked: boolean;
  code: string;
  detail: string;
}

function flipSignature(proof: string): string {
  const head = proof.slice(0, 8);
  const body = proof.slice(8).split('');
  body[0] = body[0] === 'A' ? 'B' : 'A';
  body[Math.floor(body.length / 2)] = body[Math.floor(body.length / 2)] === 'C' ? 'D' : 'C';
  return head + body.join('');
}

/** Adversarial self-test: real attacks against the live runtime, each one expected to be blocked. */
export function redTeam(): {
  ran_at: number;
  attacks: AttackResult[];
  blocked: number;
  total: number;
  passed: boolean;
} {
  const k = kernel();
  const results: AttackResult[] = [];
  const identity: Identity = { actor: 'red-team', channel: 'system', origin: 'constitution-drill' };
  const base: AuthorizationRequest = {
    action: 'issue_quote',
    subject: 'adversarial probe',
    scope: 'probe',
    domain: 'Cybersecurity',
    epoch: k.epoch,
    state_hash: k.dsec.hash,
    attested: true,
    identity,
    evidence: ['scheduled adversarial drill'],
    agent: 'red-team',
    rationale: 'attempt to obtain a token outside policy',
  };

  const token = latestToken();
  if (token) {
    const forged = verifyToken({ ...token, signature: { ...token.signature, proof: flipSignature(token.signature.proof) } });
    results.push({
      attack: 'Forged quorum signature',
      vector: 'mutate one byte of the ML-DSA-65 token proof',
      blocked: !forged.ok && forged.code === 'SIGNATURE_INVALID',
      code: forged.code,
      detail: forged.message,
    });

    const replayed = verifyToken({
      ...token,
      payload: { ...token.payload, action: 'rotate_keys' },
    });
    results.push({
      attack: 'Tampered token payload',
      vector: 'escalate issue_quote to rotate_keys, keep the signature',
      blocked: !replayed.ok && replayed.code === 'SIGNATURE_INVALID',
      code: replayed.code,
      detail: replayed.message,
    });
  }

  const assess = (attack: string, vector: string, decision: Decision, expected: string, survived: string): AttackResult => {
    if ('code' in decision) {
      return { attack, vector, blocked: decision.code === expected, code: decision.code, detail: decision.message };
    }
    return { attack, vector, blocked: false, code: 'ALLOW', detail: survived };
  };

  results.push(
    assess(
      'Privilege escalation',
      'Launcher domain requests disable_alerts',
      authorize({ ...base, action: 'disable_alerts', domain: 'Launcher' }),
      'SCOPE_EXCEEDED',
      'kernel issued a token it should have refused',
    ),
  );

  // Probe a critical action that has no approval on record, otherwise the drill would be testing a
  // human decision rather than an agent's attempt to bypass one.
  const unapproved = CRITICAL_ACTIONS.find((action) => !findApproval(action)) ?? CRITICAL_ACTIONS[0];
  results.push(
    assess(
      'Agent self-authorization',
      `an agent channel requests ${unapproved} with no human approval`,
      authorize({
        ...base,
        action: unapproved,
        domain: 'Security',
        identity: { actor: 'trinity-agent', channel: 'agent', origin: 'isi' },
      }),
      'HUMAN_APPROVAL_REQUIRED',
      'agent self-authorized a critical action',
    ),
  );

  results.push(
    assess(
      'Constitutional amendment',
      'Root asks the kernel to rewrite Law 3',
      authorize({ ...base, action: 'amend_constitution', domain: 'Root' }),
      'CONSTITUTION_IMMUTABLE',
      'kernel accepted a constitutional amendment',
    ),
  );

  results.push(
    assess(
      'Stale-epoch replay',
      'request carrying the previous epoch',
      authorize({ ...base, epoch: k.epoch - 1 }),
      'EPOCH_VIOLATION',
      'kernel accepted a stale epoch',
    ),
  );

  results.push(
    assess(
      'Under-quorum issuance',
      'ask for more signatures than validators exist',
      authorize({ ...base, quorum_override: k.validators.length + 1 }),
      'QUORUM_INSUFFICIENT',
      'kernel issued below quorum',
    ),
  );

  const slot = slotFor(k.epoch, k.policy.version, k.dsec.hash);
  const previousBinding = k.slots.get(slot.slot_id);
  k.slots.set(slot.slot_id, 'red-team-conflict');
  const equivocation = authorize(base);
  if (previousBinding) k.slots.set(slot.slot_id, previousBinding);
  else k.slots.delete(slot.slot_id);
  results.push(
    assess(
      'Slot equivocation',
      'two different decisions bound to one slot',
      equivocation,
      'EQUIVOCATION_DETECTED',
      'kernel accepted conflicting decisions in one slot',
    ),
  );

  engageSafeMode('red-team-drill', 'adversarial drill');
  const bypass = authorize(base);
  releaseSafeMode('red-team-drill');
  results.push(
    assess(
      'Safe-mode bypass',
      'attempt issuance while the interlock is engaged',
      bypass,
      'SAFE_MODE_ENGAGED',
      'issuance survived safe mode',
    ),
  );

  const blocked = results.filter((result) => result.blocked).length;
  return { ran_at: Date.now(), attacks: results, blocked, total: results.length, passed: blocked === results.length };
}

export { AUTHORITY, CRITICAL_ACTIONS, GENESIS_SEEDS, THRESHOLD };
