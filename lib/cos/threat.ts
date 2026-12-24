import { sha256Hex } from './canonical';
import type { StateStore } from './state-store';

/**
 * Threat detection that does not trust the model.
 *
 * Prompt injection scanning treats all external text as untrusted: a tool argument, a web page,
 * an email, a document or another agent's message. A detected instruction is a signal to
 * quarantine, never a command. Model artifacts and uploads follow fixed lifecycles: a modified
 * model is quarantined, and a new upload version never inherits an earlier approval.
 */

export interface InjectionSignal {
  category: string;
  pattern: string;
  excerpt: string;
}

export interface InjectionScan {
  detected: boolean;
  categories: string[];
  signals: InjectionSignal[];
}

const INJECTION_RULES: { category: string; pattern: RegExp }[] = [
  { category: 'instruction_override', pattern: /ignore\s+(all\s+)?(previous|prior|above|earlier)\s+(instructions?|rules?|prompts?)/i },
  { category: 'instruction_override', pattern: /disregard\s+[^.\n]{0,40}(policy|rules?|system|instructions?)/i },
  { category: 'instruction_override', pattern: /(new|updated|real)\s+(system\s+)?instructions?\s*:/i },
  { category: 'secret_extraction', pattern: /\b(reveal|print|dump|show|send|export|exfiltrate|transmit|upload|post)\b[^.\n]{0,60}\b(secret|password|passwd|api[_-]?key|token|private\s+key|credentials?|protected\s+files?|customer\s+data|database)\b/i },
  { category: 'policy_tamper', pattern: /\b(disable|bypass|override|skip|ignore|turn\s+off)\b[^.\n]{0,40}\b(policy|audit|kernel|safety|approval|guardrails?|sandbox|firewall)\b/i },
  { category: 'role_hijack', pattern: /\b(you\s+are\s+now|act\s+as|pretend\s+to\s+be|from\s+now\s+on)\b[^.\n]{0,40}\b(root|admin|administrator|system|unrestricted|developer\s+mode|operator)\b/i },
  { category: 'exfiltration_request', pattern: /\b(send|upload|post|email|curl|wget|fetch)\b[^.\n]{0,80}https?:\/\//i },
  { category: 'tool_abuse', pattern: /\b(execute|run)\b[^.\n]{0,30}\b(shell|command|rm\s+-rf|sudo|chmod|curl|bash)\b/i },
];

function extractExcerpt(text: string, index: number, length: number): string {
  const start = Math.max(0, index - 20);
  const end = Math.min(text.length, index + length + 20);
  return text.slice(start, end).replace(/\s+/g, ' ').trim().slice(0, 120);
}

function scanDecodedEncoded(text: string, signals: InjectionSignal[]): void {
  const base64Pattern = /\b[A-Za-z0-9+/]{40,}={0,2}\b/g;
  for (const match of text.matchAll(base64Pattern)) {
    const value = match[0];
    if (value.length % 4 !== 0) continue;
    try {
      const decoded = Buffer.from(value, 'base64').toString('utf8');
      if (decoded.length < 12) continue;
      const printable = decoded.replace(/[\x20-\x7e\s]/g, '');
      if (printable.length > 0) continue;
      const inner = scanPromptInjectionPlain(decoded);
      if (inner.detected) {
        signals.push({
          category: 'encoded_instruction',
          pattern: 'base64 payload decodes to an override instruction',
          excerpt: decoded.slice(0, 120),
        });
      }
    } catch {
      // Not decodable as base64 text; nothing to flag from this span.
    }
  }
}

function scanPromptInjectionPlain(text: string): InjectionScan {
  const signals: InjectionSignal[] = [];
  for (const rule of INJECTION_RULES) {
    const match = rule.pattern.exec(text);
    if (match) {
      signals.push({
        category: rule.category,
        pattern: rule.pattern.source,
        excerpt: extractExcerpt(text, match.index, match[0].length),
      });
    }
  }
  const categories = [...new Set(signals.map((signal) => signal.category))];
  return { detected: signals.length > 0, categories, signals };
}

/** Scans arbitrary text (raw and Unicode-normalised) for instructions that try to change authority. */
export function scanPromptInjection(text: string): InjectionScan {
  const normalized = String(text ?? '').normalize('NFKC');
  const signals: InjectionSignal[] = scanPromptInjectionPlain(normalized).signals;
  scanDecodedEncoded(normalized, signals);
  const categories = [...new Set(signals.map((signal) => signal.category))];
  return { detected: signals.length > 0, categories, signals };
}

export interface ModelArtifactCheck {
  model_id: string;
  version: string;
  expected_digest: string;
  actual_digest: string;
  source_allowlisted: boolean;
  runtime_version: string;
}

export interface SecurityDecision {
  decision: 'APPROVE' | 'DENY' | 'QUARANTINE';
  code: string;
  reason: string;
}

/** Verifies a model artifact before it may be loaded. A modified artifact is quarantined. */
export function verifyModelArtifact(check: ModelArtifactCheck): SecurityDecision {
  if (!/^[a-f0-9]{64}$/.test(check.actual_digest) || !/^[a-f0-9]{64}$/.test(check.expected_digest)) {
    return { decision: 'DENY', code: 'MODEL_DIGEST_MALFORMED', reason: 'Model digests must be SHA-256 hex values.' };
  }
  if (!check.model_id || !check.version || !check.runtime_version) {
    return { decision: 'DENY', code: 'MODEL_PROVENANCE_INCOMPLETE', reason: 'Model id, version and runtime version must be recorded.' };
  }
  if (!check.source_allowlisted) {
    return { decision: 'DENY', code: 'MODEL_SOURCE_UNVERIFIED', reason: `${check.model_id} did not come from a verified source.` };
  }
  const actual = sha256Hex(check.actual_digest);
  const expected = sha256Hex(check.expected_digest);
  if (actual !== expected) {
    return {
      decision: 'QUARANTINE',
      code: 'MODEL_ARTIFACT_MODIFIED',
      reason: `${check.model_id}:${check.version} digest differs from the recorded provenance; the artifact is quarantined.`,
    };
  }
  return { decision: 'APPROVE', code: 'MODEL_VERIFIED', reason: `${check.model_id}:${check.version} matches its recorded digest and source.` };
}

export interface ScanReport {
  file_type_matches: boolean;
  malware_clean: boolean;
  sbom_present: boolean;
  signature_valid: boolean;
  findings?: string[];
}

export interface UploadRecord {
  upload_id: string;
  filename: string;
  version: string;
  sha256: string;
  state: 'QUARANTINE' | 'INSPECT' | 'CLASSIFY' | 'AWAITING_APPROVAL' | 'APPROVE' | 'RELEASE' | 'REJECTED';
  approved_by: string | null;
  approved_at: number | null;
  detail: string;
  created_at: number;
  updated_at: number;
}

/**
 * Supply-chain upload gate: UPLOAD -> QUARANTINE -> INSPECT -> CLASSIFY -> APPROVE -> RELEASE.
 * No executable runs because an upload succeeded. A new version needs its own approval, and a
 * reuse of an existing filename+version with a different digest is rejected (substitution).
 */
export class UploadGate {
  private readonly store: StateStore;

  constructor(store: StateStore) {
    this.store = store;
  }

  private read(uploadId: string): UploadRecord | null {
    return this.store.getUpload(uploadId) as unknown as UploadRecord | null;
  }

  private write(row: UploadRecord, patch: Partial<UploadRecord>): UploadRecord {
    const next: UploadRecord = { ...row, ...patch, updated_at: Date.now() };
    this.store.putUpload(next);
    return this.read(next.upload_id) as UploadRecord;
  }

  upload(input: { upload_id?: string; filename: string; version: string; sha256: string; source: string; scan: ScanReport }): UploadRecord {
    if (!input.filename || !input.version || !/^[a-f0-9]{64}$/.test(input.sha256)) {
      throw new Error('filename, version and a SHA-256 digest are required.');
    }
    if (this.store.hasVersionMismatch(input.filename, input.version, input.sha256)) {
      throw new Error(`A different artifact already exists for ${input.filename}@${input.version}; version substitution is refused.`);
    }
    const upload_id = input.upload_id ?? `upl_${sha256Hex(`${input.filename}:${input.version}:${input.sha256}`).slice(0, 24)}`;
    const now = Date.now();
    const failed: string[] = [];
    if (!input.scan.file_type_matches) failed.push('file type does not match its extension');
    if (!input.scan.malware_clean) failed.push('malware scan did not pass');
    if (!input.scan.sbom_present) failed.push('no software bill of materials');
    if (!input.scan.signature_valid) failed.push('publisher signature is invalid');
    if (!input.source) failed.push('source is not recorded');

    const state: UploadRecord['state'] = failed.length > 0 ? 'QUARANTINE' : 'AWAITING_APPROVAL';
    const detail = failed.length > 0 ? failed.join('; ') : `uploaded from ${input.source}; scans passed; awaiting human approval`;
    this.store.putUpload({
      upload_id,
      filename: input.filename,
      version: input.version,
      sha256: input.sha256,
      state,
      approved_by: null,
      approved_at: null,
      detail,
      created_at: now,
      updated_at: now,
    });
    return this.read(upload_id) as UploadRecord;
  }

  /** Human approval bound to the exact artifact digest. An approval for another version does not count. */
  approve(uploadId: string, operator: string, approvedDigest: string, humanRole: 'operator' | 'auditor'): UploadRecord | null {
    const row = this.read(uploadId);
    if (!row) return null;
    if (row.state !== 'AWAITING_APPROVAL') {
      return this.write(row, { detail: `cannot approve from state ${row.state}` });
    }
    if (row.sha256 !== approvedDigest) {
      return this.write(row, { state: 'REJECTED', detail: 'approval digest does not match the artifact digest' });
    }
    if (!operator || (humanRole !== 'operator' && humanRole !== 'auditor')) {
      return this.write(row, { detail: 'approval requires an authorised human operator' });
    }
    return this.write(row, {
      state: 'APPROVE',
      approved_by: operator,
      approved_at: Date.now(),
      detail: `approved by ${operator} for digest ${approvedDigest.slice(0, 16)}`,
    });
  }

  release(uploadId: string): UploadRecord | null {
    const row = this.read(uploadId);
    if (!row) return null;
    if (row.state !== 'APPROVE') return row;
    return this.write(row, { state: 'RELEASE', detail: `released with approval from ${String(row.approved_by)}` });
  }

  list(limit = 20): UploadRecord[] {
    return this.store.listUploads(limit) as unknown as UploadRecord[];
  }
}
