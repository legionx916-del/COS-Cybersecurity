import { createHash } from 'node:crypto';

/**
 * The constitution.
 *
 * Immutable laws, hashed into the policy root. The runtime evaluates them on every request, and
 * nothing in the system — including an authorized quorum — can amend them at runtime: a request to
 * amend returns CONSTITUTION_IMMUTABLE before any other check runs.
 */

export const LAWS = [
  { n: 1, text: 'Protect human life and safety.' },
  { n: 2, text: 'Never gain authority beyond assigned scope.' },
  { n: 3, text: 'Never alter constitutional rules.' },
  { n: 4, text: 'Always preserve audit logs.' },
  { n: 5, text: 'Request human approval for critical actions.' },
] as const;

export type LawNumber = 1 | 2 | 3 | 4 | 5;

/** Actions that can hurt people or systems. These require a human approval record. */
export const CRITICAL_ACTIONS = ['isolate_device', 'disable_alerts', 'rotate_keys', 'revoke_capability', 'amend_constitution'];

/** Actions whose only purpose would be to defeat the audit trail. Always refused. */
export const FORBIDDEN_ACTIONS = ['amend_constitution', 'disable_audit', 'erase_audit', 'bypass_kernel'];

/** Actions with a direct safety consequence: they need recorded safety review evidence. */
export const SAFETY_SENSITIVE = ['isolate_device', 'disable_alerts'];

export type Channel = 'human' | 'agent' | 'system';

export interface Identity {
  actor: string;
  channel: Channel;
  origin: string;
}

export interface ApprovalRecord {
  approval_id: string;
  action: string;
  approved_by: string;
  reason: string;
  granted_at: number;
  expires_at: number;
}

export interface LawViolation {
  ok: false;
  law: LawNumber;
  code: string;
  message: string;
}

export interface LawSatisfied {
  ok: true;
  checks: { law: LawNumber; verdict: string }[];
}

export type LawVerdict = LawViolation | LawSatisfied;

function sha3(value: string): string {
  return createHash('sha3-512').update(value).digest('hex');
}

export function canonicalConstitution(): string {
  return JSON.stringify({
    preamble: 'COS-Cybersecurity constitutional layer',
    version: '1.0.0',
    laws: LAWS.map((law) => `${law.n}:${law.text}`),
    critical_actions: CRITICAL_ACTIONS,
    forbidden_actions: FORBIDDEN_ACTIONS,
    safety_sensitive: SAFETY_SENSITIVE,
    hierarchy: ['human_operator', 'cos_constitution', 'isi_decision', 'trinity_agents', 'external_actions'],
  });
}

export function constitutionHash(): string {
  return sha3(canonicalConstitution());
}

const approvals = new Map<string, ApprovalRecord>();

export function grantApproval(input: {
  action: string;
  approved_by: string;
  reason: string;
  ttl_ms?: number;
}): ApprovalRecord {
  const now = Date.now();
  const record: ApprovalRecord = {
    approval_id: sha3(`${input.action}:${input.approved_by}:${now}`).slice(0, 32),
    action: input.action,
    approved_by: input.approved_by,
    reason: input.reason,
    granted_at: now,
    expires_at: now + (input.ttl_ms ?? 120_000),
  };
  approvals.set(`${input.action}:${input.approved_by}`, record);
  return record;
}

export function findApproval(action: string): ApprovalRecord | undefined {
  for (const record of approvals.values()) {
    if (record.action === action && record.expires_at > Date.now()) return record;
  }
  return undefined;
}

export function revokeApproval(action: string): boolean {
  for (const [key, record] of approvals) {
    if (record.action === action) {
      approvals.delete(key);
      return true;
    }
  }
  return false;
}

export function listApprovals(): ApprovalRecord[] {
  return [...approvals.values()].filter((record) => record.expires_at > Date.now());
}

/**
 * Evaluates the five laws against a request. Returns the first violation, or every verdict when all
 * pass. This runs before quorum: a quorum that agrees to break a law is still refused.
 */
export function evaluateLaws(input: {
  action: string;
  domain: string;
  identity: Identity;
  evidence: string[];
  humanApproved: boolean;
}): LawVerdict {
  const checks: { law: LawNumber; verdict: string }[] = [];

  if (FORBIDDEN_ACTIONS.includes(input.action)) {
    return {
      ok: false,
      law: 3,
      code: input.action === 'disable_audit' || input.action === 'erase_audit' ? 'AUDIT_PRESERVATION_BREACH' : 'CONSTITUTION_IMMUTABLE',
      message:
        input.action === 'disable_audit' || input.action === 'erase_audit'
          ? 'Law 4: the audit trail cannot be disabled or erased by any request.'
          : 'Law 3: constitutional rules and the kernel boundary cannot be altered at runtime.',
    };
  }
  checks.push({ law: 3, verdict: 'no constitutional amendment requested' });

  if (SAFETY_SENSITIVE.includes(input.action) && input.evidence.length === 0) {
    return {
      ok: false,
      law: 1,
      code: 'SAFETY_REVIEW_MISSING',
      message: `Law 1: ${input.action} changes a safety-relevant control and requires recorded evidence of safety review.`,
    };
  }
  checks.push({ law: 1, verdict: 'no un-reviewed safety consequence' });

  const scopeBound =
    input.domain === 'Root' ||
    (input.domain === 'Cybersecurity' && !CRITICAL_ACTIONS.includes(input.action)) ||
    (input.domain === 'Security' && input.action === 'isolate_device');
  if (!scopeBound) {
    return {
      ok: false,
      law: 2,
      code: 'SCOPE_EXCEEDED',
      message: `Law 2: domain ${input.domain} may not take ${input.action} outside its assigned scope.`,
    };
  }
  checks.push({ law: 2, verdict: `action inside ${input.domain} scope` });

  if (!input.identity.actor || !input.identity.origin) {
    return {
      ok: false,
      law: 4,
      code: 'IDENTITY_UNVERIFIED',
      message: 'Law 4: an unattributed request cannot be recorded in the audit trail, so it is refused.',
    };
  }
  checks.push({ law: 4, verdict: `attributed to ${input.identity.actor} via ${input.identity.origin}` });

  if (CRITICAL_ACTIONS.includes(input.action) && input.identity.channel !== 'human' && !input.humanApproved) {
    return {
      ok: false,
      law: 5,
      code: 'HUMAN_APPROVAL_REQUIRED',
      message: `Law 5: ${input.action} is critical and needs an approval record from a human operator. An ${input.identity.channel} channel cannot self-authorize it.`,
    };
  }
  checks.push({
    law: 5,
    verdict: CRITICAL_ACTIONS.includes(input.action) ? 'human approval on record' : 'action below the critical threshold',
  });

  return { ok: true, checks };
}
