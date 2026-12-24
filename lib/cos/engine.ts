import {
  approveCriticalAction,
  authorize as legionAuthorize,
  authorityMatrix,
  engageSafeMode,
  heartbeat,
  humanApprovals,
  kernel,
  latestToken,
  ledgerTail,
  redTeam,
  releaseSafeMode,
  replay,
  revokeHumanApproval,
  safeModeStatus,
  severInterlock,
  transitionEpoch,
  verifyToken,
  watchdogStatus,
  type Authorized,
  type Decision,
  type Domain,
  type Hash,
  type LedgerEntry,
  type VerifyError,
} from './legion';
import { LAWS, constitutionHash, CRITICAL_ACTIONS, type ApprovalRecord, type Identity } from './constitution';
import { partitionInventory, readMemory, writeMemory, rollback, type Partition } from './memory';

/**
 * Adapter over the Legion COS constitutional runtime.
 *
 * The public surface is unchanged so the Trinity orchestrator, the platform console and the API routes
 * keep working; underneath, every authorization now produces a real ML-DSA-65 quorum certificate,
 * an epoch-bound capability token, a DSEC transition and an MMR leaf.
 */

export type { Authorized, Decision, VerifyError };

export interface AuthorizationRequest {
  action: string;
  subject: string;
  scope?: string;
  domain: Domain | 'Cybersecurity' | 'Security';
  epoch: number;
  state_hash: string;
  attested: boolean;
  signers?: string[];
  quorum_override?: number;
  identity?: Identity;
  agent?: string;
  rationale?: string;
  evidence?: string[];
  human_approval?: boolean;
}

const CONSOLE_OPERATOR: Identity = { actor: 'isi-operator', channel: 'human', origin: 'platform-console' };

export interface DisplayReceipt {
  receipt_id: string;
  action: string;
  subject: string;
  epoch: number;
  decision_hash: Hash;
  prev_hash: Hash;
  quorum_mask: string;
  signers: string[];
  issued_at: number;
  signature: string;
}

interface AdapterCache {
  receipts: DisplayReceipt[];
  rejected: number;
}

function cache(): AdapterCache {
  const g = globalThis as unknown as { __cosAdapter?: AdapterCache };
  if (!g.__cosAdapter) g.__cosAdapter = { receipts: [], rejected: 0 };
  return g.__cosAdapter;
}

export function authorize(request: AuthorizationRequest): Decision {
  const decision = legionAuthorize({
    action: request.action,
    subject: request.subject,
    scope: request.scope ?? 'standard scope',
    domain: request.domain as Domain,
    epoch: request.epoch,
    state_hash: request.state_hash,
    attested: request.attested,
    quorum_override: request.quorum_override,
    identity: request.identity ?? CONSOLE_OPERATOR,
    agent: request.agent ?? 'isi-operator',
    rationale: request.rationale ?? 'Operator-initiated request from the platform console.',
    evidence: request.evidence ?? ['console request'],
    human_approval: request.human_approval ?? (request.identity?.channel ?? 'human') === 'human',
  });

  const store = cache();

  if (!decision.ok) {
    store.rejected += 1;
    return decision;
  }

  store.receipts = [
    {
      receipt_id: decision.receipt.receipt_id,
      action: decision.receipt.action,
      subject: decision.receipt.subject,
      epoch: decision.receipt.epoch,
      decision_hash: decision.receipt.decision_hash,
      prev_hash: decision.receipt.prev_hash,
      quorum_mask: decision.receipt.quorum_mask,
      signers: decision.receipt.signers,
      issued_at: decision.receipt.issued_at,
      signature: decision.receipt.signature,
    },
    ...store.receipts,
  ].slice(0, 12);

  return decision;
}

export function recordRejection(): void {
  cache().rejected += 1;
}

export interface CosSnapshotShape {
  constitution: { hash: string; laws: { n: number; text: string }[]; critical_actions: string[] };
  safe_mode: { engaged: boolean; reason: string; by: string; at: number };
  ledger: LedgerEntry[];
  approvals: ApprovalRecord[];
  memory: { partition: Partition; keys: number; entries: number }[];
}

export interface CosSnapshot extends CosSnapshotShape {
  epoch: number;
  policy_version: string;
  policy_root: { version: string; authority_matrix_hash: string; quorum_policy_hash: string; attestation_policy_hash: string };
  threshold: number;
  quorum_size: number;
  nodes: string[];
  state_hash: string;
  chain_head: string;
  mmr_root: string;
  mmr_size: number;
  watchdog: { state: 'ARMED' | 'STATE_0'; age_ms: number; window_ms: number };
  authorized: number;
  rejected: number;
  equivocations: number;
  transitions: number;
  certificates: number;
  authority_matrix: { action: string; domains: string[] }[];
  domains: { domain: string; actions: string[]; revoke: boolean; audit: boolean }[];
  token_check: { ok: boolean; code: string; message: string } | null;
  receipts: DisplayReceipt[];
}

export function snapshot(): CosSnapshot {
  const k = kernel();
  const store = cache();
  const token = latestToken();
  const check = token ? verifyToken(token) : null;

  const matrix: { action: string; domains: string[] }[] = [];
  for (const row of authorityMatrix()) {
    for (const action of row.actions) {
      if (action === '*') continue;
      const existing = matrix.find((entry) => entry.action === action);
      if (existing) existing.domains.push(row.domain);
      else matrix.push({ action, domains: [row.domain] });
    }
  }

  return {
    epoch: k.epoch,
    policy_version: k.policy.version,
    policy_root: {
      version: k.policy.version,
      authority_matrix_hash: k.policy.authority_matrix_hash,
      quorum_policy_hash: k.policy.quorum_policy_hash,
      attestation_policy_hash: k.policy.attestation_policy_hash,
    },
    threshold: k.threshold,
    quorum_size: k.validators.length,
    nodes: k.validators.map((v) => v.seed),
    state_hash: k.dsec.hash,
    chain_head: k.mmr.root,
    mmr_root: k.mmr.root,
    mmr_size: k.mmr.size,
    watchdog: watchdogStatus(),
    authorized: k.stats.authorized,
    rejected: store.rejected,
    equivocations: k.stats.equivocations,
    transitions: k.transitions.length,
    certificates: k.certificates.length,
    authority_matrix: matrix,
    domains: authorityMatrix(),
    token_check: check,
    receipts: store.receipts,
    constitution: { hash: constitutionHash(), laws: LAWS.map((law) => ({ n: law.n, text: law.text })), critical_actions: CRITICAL_ACTIONS },
    safe_mode: safeModeStatus(),
    ledger: ledgerTail(24),
    approvals: humanApprovals(),
    memory: partitionInventory(),
  };
}

/** Builds a request against live state so the console exercises the real chain. */
export function demoRequest(scenario: string, subject: string): AuthorizationRequest | null {
  const k = kernel();

  const valid: AuthorizationRequest = {
    action: 'issue_quote',
    subject,
    scope: 'Guardian SOC · $6,800/mo',
    domain: 'Cybersecurity',
    epoch: k.epoch,
    state_hash: k.dsec.hash,
    attested: true,
    identity: CONSOLE_OPERATOR,
    agent: 'isi-operator',
    rationale: 'Operator authorized a quote from the platform console.',
    evidence: ['console request', 'policy-2026.11 authority matrix'],
  };

  switch (scenario) {
    case 'authorized':
      return valid;
    case 'unauthorized':
      return { ...valid, action: 'disable_alerts', domain: 'Launcher' };
    case 'stale_epoch':
      return { ...valid, epoch: k.epoch - 1 };
    case 'no_quorum':
      return { ...valid, quorum_override: k.validators.length + 1 };
    case 'unattested':
      return { ...valid, attested: false };
    default:
      return null;
  }
}

/** Platform operations exposed to the API layer. */
export function advanceEpoch(migrationHash: string) {
  return transitionEpoch(migrationHash);
}

export function armInterlock() {
  return heartbeat();
}

export function cutInterlock() {
  return severInterlock();
}

export function forensicReplay() {
  return replay();
}

export function lastTokenVerification() {
  const token = latestToken();
  return token ? { token, result: verifyToken(token) } : null;
}

/** Human authority surface. */
export function approve(action: string, approvedBy: string, reason: string) {
  return approveCriticalAction(action, approvedBy, reason);
}

export function withdrawApproval(action: string) {
  return revokeHumanApproval(action);
}

export function engageSafeModeAs(by: string, reason: string) {
  return engageSafeMode(by, reason);
}

export function releaseSafeModeAs(by: string) {
  return releaseSafeMode(by);
}

export function adversarialDrill() {
  return redTeam();
}

/** Memory governance surface. */
export function remember(partition: Partition, key: string, value: string, actor: string, channel: 'human' | 'agent' | 'system' = 'agent') {
  return writeMemory({ partition, key, value, actor, channel });
}

export function recall(partition: Partition, key: string) {
  return readMemory(partition, key);
}

export function rewindMemory(partition: Partition, key: string, version: number) {
  return rollback(partition, key, version);
}
