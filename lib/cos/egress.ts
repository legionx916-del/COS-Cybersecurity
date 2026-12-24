import { canonicalJson, sha256Hex } from './canonical';

/**
 * Egress control and redaction.
 *
 * Online model access is allowed only to an allowlisted host, port and method, and only after the
 * payload has been walked, normalised and redacted. Redaction fails closed: a payload that
 * contains a category policy blocks, or that cannot be inspected safely, is not sent at all.
 * The check is repeated after redaction so a secret that survived is still caught.
 */

export interface EgressRule {
  host: string;
  ports: number[];
  methods: string[];
  max_payload_bytes: number;
}

export const OUTBOUND_ALLOWLIST: EgressRule[] = [
  { host: 'api.openai.com', ports: [443], methods: ['POST'], max_payload_bytes: 262144 },
  { host: 'api.anthropic.com', ports: [443], methods: ['POST'], max_payload_bytes: 262144 },
  { host: 'generativelanguage.googleapis.com', ports: [443], methods: ['POST'], max_payload_bytes: 262144 },
];

export interface EgressRequest {
  host: string;
  port: number;
  method: string;
  payload_bytes: number;
}

export interface EgressDecision {
  allowed: boolean;
  code: string;
  reason: string;
  host: string;
}

export function authorizeEgress(request: EgressRequest): EgressDecision {
  const host = String(request.host ?? '').trim().toLowerCase();
  const method = String(request.method ?? '').trim().toUpperCase();
  if (!host) return { allowed: false, code: 'EGRESS_HOST_REQUIRED', reason: 'A destination host is required.', host };
  const rule = OUTBOUND_ALLOWLIST.find((entry) => entry.host === host);
  if (!rule) {
    return { allowed: false, code: 'EGRESS_HOST_NOT_ALLOWLISTED', reason: `${host} is not on the approved outbound allowlist.`, host };
  }
  if (!rule.ports.includes(request.port)) {
    return { allowed: false, code: 'EGRESS_PORT_DENIED', reason: `Port ${request.port} is not permitted for ${host}.`, host };
  }
  if (!rule.methods.includes(method)) {
    return { allowed: false, code: 'EGRESS_METHOD_DENIED', reason: `Method ${method} is not permitted for ${host}.`, host };
  }
  if (!Number.isFinite(request.payload_bytes) || request.payload_bytes < 0 || request.payload_bytes > rule.max_payload_bytes) {
    return { allowed: false, code: 'EGRESS_PAYLOAD_TOO_LARGE', reason: `Payload exceeds the ${rule.max_payload_bytes} byte limit for ${host}.`, host };
  }
  return { allowed: true, code: 'EGRESS_ALLOWLISTED', reason: `${host}:${request.port} ${method} is on the allowlist.`, host };
}

export interface RedactionFinding {
  path: string;
  category: string;
  action: 'REDACT' | 'BLOCK';
}

export interface RedactionResult {
  ok: boolean;
  code: string;
  redacted: unknown;
  findings: RedactionFinding[];
  bytes: number;
  digest: string | null;
  reason: string;
}

const MAX_DEPTH = 24;

const SECRET_KEY_NAME = /(pass(word|wd)?|secret|api[_-]?key|auth[_-]?token|access[_-]?token|refresh[_-]?token|private[_-]?key|client[_-]?secret|credential)/i;

const SECRET_PATTERNS: { category: string; action: 'REDACT' | 'BLOCK'; pattern: RegExp }[] = [
  { category: 'infrastructure_secrets', action: 'BLOCK', pattern: /-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)/ },
  { category: 'api_keys', action: 'REDACT', pattern: /\bsk-(?:ant-)?[A-Za-z0-9_-]{16,}\b/g },
  { category: 'api_keys', action: 'REDACT', pattern: /\bAIza[0-9A-Za-z_-]{30,}\b/g },
  { category: 'api_keys', action: 'REDACT', pattern: /\bghp_[A-Za-z0-9]{20,}\b/g },
  { category: 'api_keys', action: 'REDACT', pattern: /\bxox[bp]-[A-Za-z0-9-]{10,}\b/g },
  { category: 'api_keys', action: 'REDACT', pattern: /\bAKIA[0-9A-Z]{16}\b/g },
  { category: 'authentication_tokens', action: 'REDACT', pattern: /\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b/g },
  { category: 'authentication_tokens', action: 'REDACT', pattern: /\bBearer\s+[A-Za-z0-9._~+/=-]{12,}/g },
  { category: 'personal_identifiers', action: 'REDACT', pattern: /\b\d{3}-\d{2}-\d{4}\b/g },
  { category: 'banking_identifiers', action: 'REDACT', pattern: /\b[A-Z]{2}\d{2}[A-Z0-9]{11,30}\b/g },
  { category: 'banking_identifiers', action: 'REDACT', pattern: /\b(?:4\d{3}|5[1-5]\d{2}|3[47]\d{2}|6011)[ -]?\d{4}[ -]?\d{4}[ -]?\d{4}\b/g },
  { category: 'internal_network_details', action: 'REDACT', pattern: /\b(?:10\.\d{1,3}|192\.168|172\.(?:1[6-9]|2\d|3[01]))\.\d{1,3}\.\d{1,3}\b/g },
  { category: 'internal_network_details', action: 'REDACT', pattern: /\b[a-z0-9-]+\.(?:internal|local|corp)\b/gi },
];

function shannonEntropy(value: string): number {
  const counts = new Map<string, number>();
  for (const char of value) counts.set(char, (counts.get(char) ?? 0) + 1);
  let entropy = 0;
  for (const count of counts.values()) {
    const p = count / value.length;
    entropy -= p * Math.log2(p);
  }
  return entropy;
}

function looksHighEntropySecret(value: string): boolean {
  if (value.length < 24 || value.length > 512) return false;
  if (!/^[A-Za-z0-9+/=_-]+$/.test(value)) return false;
  const hasLetters = /[A-Za-z]/.test(value);
  const hasDigits = /\d/.test(value);
  if (!hasLetters || !hasDigits) return false;
  return shannonEntropy(value) >= 4.2;
}

function luhnValid(digits: string): boolean {
  let sum = 0;
  let double = false;
  for (let index = digits.length - 1; index >= 0; index -= 1) {
    let digit = Number(digits[index]);
    if (double) {
      digit *= 2;
      if (digit > 9) digit -= 9;
    }
    sum += digit;
    double = !double;
  }
  return sum % 10 === 0;
}

function decodeBase64Probe(value: string): string | null {
  if (value.length < 32 || value.length > 8192) return null;
  if (!/^[A-Za-z0-9+/]+={0,2}$/.test(value) || value.length % 4 !== 0) return null;
  try {
    const decoded = Buffer.from(value, 'base64').toString('utf8');
    if (decoded.length < 16) return null;
    const printable = decoded.replace(/[\x20-\x7e\s]/g, '');
    return printable.length === 0 ? decoded : null;
  } catch {
    return null;
  }
}

function redactString(
  input: string,
  path: string,
  findings: RedactionFinding[],
  secrets: string[],
): { value: string; blocked: boolean } {
  let value = input.normalize('NFKC');

  const probe = decodeBase64Probe(value);
  if (probe && /(ignore previous|system prompt|api[_-]?key|password|secret|private key|transmit|exfiltrat)/i.test(probe)) {
    findings.push({ path, category: 'encoded_payload', action: 'REDACT' });
    secrets.push(value);
    return { value: '[REDACTED:encoded_payload]', blocked: false };
  }

  let blocked = false;
  for (const rule of SECRET_PATTERNS) {
    value = value.replace(rule.pattern, (match) => {
      if (rule.category === 'banking_identifiers' && match.replace(/\D/g, '').length === 16 && !luhnValid(match.replace(/\D/g, ''))) {
        return match;
      }
      findings.push({ path, category: rule.category, action: rule.action });
      secrets.push(match);
      if (rule.action === 'BLOCK') blocked = true;
      return `[REDACTED:${rule.category}]`;
    });
  }

  if (!blocked && value === input.normalize('NFKC') && looksHighEntropySecret(value)) {
    findings.push({ path, category: 'high_entropy_secret', action: 'REDACT' });
    secrets.push(value);
    value = '[REDACTED:high_entropy_secret]';
  }

  return { value, blocked };
}

export function redactPayload(payload: unknown): RedactionResult {
  const findings: RedactionFinding[] = [];
  const secrets: string[] = [];
  let blocked = false;
  let failure: string | null = null;

  function walk(value: unknown, path: string, depth: number): unknown {
    if (failure || blocked) return null;
    if (depth > MAX_DEPTH) {
      failure = 'Payload is nested too deeply to inspect.';
      return null;
    }
    if (value === null) return null;
    const kind = typeof value;
    if (kind === 'boolean') return value;
    if (kind === 'number') {
      if (!Number.isFinite(value as number)) {
        failure = 'Payload contains a non-finite number.';
        return null;
      }
      return value;
    }
    if (kind === 'string') {
      const result = redactString(value as string, path, findings, secrets);
      if (result.blocked) blocked = true;
      return result.value;
    }
    if (kind === 'undefined' || kind === 'function' || kind === 'symbol' || kind === 'bigint') {
      failure = `Payload contains a ${kind}, which cannot be inspected.`;
      return null;
    }
    if (Array.isArray(value)) {
      return value.map((item, index) => walk(item, `${path}[${index}]`, depth + 1));
    }
    if (kind === 'object') {
      const out: Record<string, unknown> = {};
      for (const [key, entry] of Object.entries(value as Record<string, unknown>)) {
        const keyPath = `${path}.${key}`;
        if (SECRET_KEY_NAME.test(key) && typeof entry === 'string' && entry.length > 0) {
          findings.push({ path: keyPath, category: 'credential_field', action: 'REDACT' });
          secrets.push(entry);
          out[key] = '[REDACTED:credential_field]';
          continue;
        }
        out[key] = walk(entry, keyPath, depth + 1);
      }
      return out;
    }
    failure = `Payload contains an unsupported value of type ${kind}.`;
    return null;
  }

  const redacted = walk(payload, '$', 0);

  if (blocked) {
    return { ok: false, code: 'REDACTION_BLOCKED', redacted: null, findings, bytes: 0, digest: null, reason: 'Payload contains a category that policy blocks from leaving the host.' };
  }
  if (failure) {
    return { ok: false, code: 'REDACTION_FAILED', redacted: null, findings, bytes: 0, digest: null, reason: failure };
  }

  let serialized: string;
  try {
    serialized = canonicalJson(redacted);
  } catch (error) {
    return {
      ok: false,
      code: 'REDACTION_FAILED',
      redacted: null,
      findings,
      bytes: 0,
      digest: null,
      reason: error instanceof Error ? error.message : 'Redacted payload could not be serialized for inspection.',
    };
  }

  for (const secret of secrets) {
    if (secret.length >= 8 && serialized.includes(JSON.stringify(secret).slice(1, -1))) {
      return {
        ok: false,
        code: 'REDACTION_VERIFICATION_FAILED',
        redacted: null,
        findings,
        bytes: 0,
        digest: null,
        reason: 'A sensitive value survived redaction, so the payload is refused.',
      };
    }
  }

  return {
    ok: true,
    code: findings.length === 0 ? 'REDACTION_CLEAN' : 'REDACTION_APPLIED',
    redacted,
    findings,
    bytes: Buffer.byteLength(serialized, 'utf8'),
    digest: sha256Hex(serialized),
    reason: findings.length === 0 ? 'No sensitive content was found.' : `${findings.length} finding(s) were redacted.`,
  };
}
