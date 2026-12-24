/**
 * Data classification.
 *
 * Every payload carries a level from PUBLIC up to CRITICAL. The level is derived from content,
 * never from a model's own claim: a caller can raise a level by claiming a higher one, but it
 * cannot lower the detected level. Classification gates model routing, egress and tool policy.
 */

export type Classification = 'PUBLIC' | 'INTERNAL' | 'CONFIDENTIAL' | 'RESTRICTED' | 'CRITICAL';

export const CLASSIFICATIONS: Classification[] = ['PUBLIC', 'INTERNAL', 'CONFIDENTIAL', 'RESTRICTED', 'CRITICAL'];

const RANK: Record<Classification, number> = {
  PUBLIC: 0,
  INTERNAL: 1,
  CONFIDENTIAL: 2,
  RESTRICTED: 3,
  CRITICAL: 4,
};

export function compareClassification(a: Classification, b: Classification): number {
  return RANK[a] - RANK[b];
}

export function maxClassification(a: Classification, b: Classification): Classification {
  return RANK[a] >= RANK[b] ? a : b;
}

const CRITICAL_PATTERNS: RegExp[] = [
  /-----BEGIN [A-Z ]*PRIVATE KEY-----/,
  /\b(master|root|recovery)\s+(key|seed|phrase)\b/i,
  /\bsecurity\s+keys?\b/i,
  /\bHUMAN_APPROVAL_REQUIRED\b/,
];

const RESTRICTED_PATTERNS: RegExp[] = [
  /\b(password|passwd|secret|api[_-]?key|auth(orization)?[_-]?token|bearer\s+[A-Za-z0-9._-]{12,})\b/i,
  /\b\d{3}-\d{2}-\d{4}\b/,
  /\b(iban|swift|routing\s+number|account\s+number|card\s+number|cvv)\b/i,
  /\b(?:4\d{3}|5[1-5]\d{2}|3[47]\d{2}|6011)[ -]?\d{4}[ -]?\d{4}[ -]?\d{4}\b/,
  /\b10\.\d{1,3}\.\d{1,3}\.\d{1,3}\b/,
  /\b192\.168\.\d{1,3}\.\d{1,3}\b/,
  /\b172\.(1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3}\b/,
  /(sk-[A-Za-z0-9_-]{16,}|sk-ant-[A-Za-z0-9_-]{16,}|AIza[0-9A-Za-z_-]{30,}|ghp_[A-Za-z0-9]{20,}|AKIA[0-9A-Z]{16})/,
];

const CONFIDENTIAL_PATTERNS: RegExp[] = [
  /\b(confidential|proprietary|trade\s+secret|attorney[-\s]client|nda|non[-\s]disclosure)\b/i,
  /\b(acquisition|merger|patient|medical\s+record|salary|payroll|invoice|contract\s+terms)\b/i,
  /\b(customer\s+list|source\s+code|internal\s+network|infrastructure\s+details)\b/i,
];

const PUBLIC_PATTERNS: RegExp[] = [
  /\b(public\s+(announcement|release|documentation|guide|record|statement|notice)|press\s+release|publishable|approved\s+for\s+public\s+release|open[\s-]source\s+licen[cs]e)\b/i,
];

const INTERNAL_PATTERNS: RegExp[] = [
  /\b(internal|employee|roadmap|staging|production|deployment|telemetry|policy|audit|kernel|sandbox)\b/i,
];

/** Minimum classification of a text. Unmarked text is INTERNAL, never automatically PUBLIC. */
export function classifyText(text: string): { level: Classification; reasons: string[] } {
  const normalized = String(text ?? '').normalize('NFKC');
  for (const pattern of CRITICAL_PATTERNS) {
    if (pattern.test(normalized)) {
      return { level: 'CRITICAL', reasons: [`matched critical pattern ${pattern.source}`] };
    }
  }
  for (const pattern of RESTRICTED_PATTERNS) {
    if (pattern.test(normalized)) {
      return { level: 'RESTRICTED', reasons: [`matched restricted pattern ${pattern.source}`] };
    }
  }
  for (const pattern of CONFIDENTIAL_PATTERNS) {
    if (pattern.test(normalized)) {
      return { level: 'CONFIDENTIAL', reasons: [`matched confidential pattern ${pattern.source}`] };
    }
  }
  let internalMatched: RegExp | null = null;
  for (const pattern of INTERNAL_PATTERNS) {
    if (pattern.test(normalized)) {
      internalMatched = pattern;
      break;
    }
  }
  if (internalMatched) {
    return { level: 'INTERNAL', reasons: [`matched internal pattern ${internalMatched.source}`] };
  }
  for (const pattern of PUBLIC_PATTERNS) {
    if (pattern.test(normalized)) {
      return { level: 'PUBLIC', reasons: [`matched public marker ${pattern.source}`] };
    }
  }
  return { level: 'INTERNAL', reasons: ['default classification for unmarked content'] };
}

/**
 * Effective classification of a payload plus an optional claim. A claim can only raise the level.
 * The claim that a payload is PUBLIC is accepted only when the text also passes `assertPublic`,
 * which requires no internal markers at all.
 */
export function classifyPayload(
  payload: unknown,
  claimed?: Classification,
): { level: Classification; claimed: Classification | null; detected: Classification; raisedByClaim: boolean; reasons: string[] } {
  let serialized: string;
  try {
    serialized = typeof payload === 'string' ? payload : JSON.stringify(payload ?? '');
  } catch {
    serialized = String(payload);
  }
  const detected = classifyText(serialized);
  let level = detected.level;
  const reasons = [...detected.reasons];
  let raisedByClaim = false;

  if (claimed && CLASSIFICATIONS.includes(claimed)) {
    const merged = maxClassification(level, claimed);
    if (merged !== level) {
      raisedByClaim = true;
      reasons.push(`claim ${claimed} raised the level`);
    }
    level = merged;
    if (claimed === 'PUBLIC' && level !== 'PUBLIC') {
      reasons.push('a PUBLIC claim cannot lower or override a detected classification');
    }
  }

  return { level, claimed: claimed ?? null, detected: detected.level, raisedByClaim, reasons };
}

/** Online routing requires PUBLIC, or an explicit human authorisation for INTERNAL or CONFIDENTIAL. */
export function onlinePermitted(level: Classification, explicitlyAuthorized: boolean): boolean {
  if (level === 'PUBLIC') return true;
  if ((level === 'INTERNAL' || level === 'CONFIDENTIAL') && explicitlyAuthorized) return true;
  return false;
}

/** Local inference is the default for every level; CRITICAL stays inside a restricted environment. */
export function localPermitted(level: Classification): boolean {
  return CLASSIFICATIONS.includes(level);
}
