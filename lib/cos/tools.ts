import vm from 'node:vm';
import fs from 'node:fs';
import { performance } from 'node:perf_hooks';
import { digestJson, sha256Hex } from './canonical';
import { snapshot as constitutionalSnapshot } from './engine';
import type { AuditLog } from './audit';
import type { CapabilityAuthority } from './capabilities';
import type { ExecutionProfileName } from './policy';
import type { JsonSchema } from './schema';
import type { StateStore } from './state-store';

/**
 * The trusted tool registry.
 *
 * A tool is resolved from this frozen registry, never from a function an agent supplies. Every
 * entry declares its input schema, execution profile and whether it needs a broker that is not
 * present in this process. The functions below are real implementations: deterministic local
 * reads, chain verification, a Node `vm` sandbox for code validation and tests, and session
 * revocation. Hardware, payment and policy verbs are registered so policy can govern them, but
 * they return a typed denial because no hardware or payment broker is connected here.
 */

export class ToolDenied extends Error {
  readonly code: string;
  constructor(code: string, message: string) {
    super(message);
    this.name = 'ToolDenied';
    this.code = code;
  }
}

export interface ToolActor {
  agent_id: string;
  role: string;
  request_id: string;
}

export interface ToolContext {
  audit: AuditLog;
  store: StateStore;
  capabilities: CapabilityAuthority;
  actor: ToolActor;
}

export type ToolBrokerRequirement = 'hardware' | 'payment' | 'policy' | null;

export interface ToolDefinition {
  id: string;
  description: string;
  input_schema: JsonSchema;
  profile: ExecutionProfileName;
  dual_control: boolean;
  high_impact: boolean;
  requires_broker: ToolBrokerRequirement;
  run: (args: Record<string, unknown>, context: ToolContext) => Record<string, unknown>;
}

const VOID_SCHEMA: JsonSchema = { type: 'object', properties: {}, additionalProperties: false, required: [] };

const DEVICE_SCHEMA: JsonSchema = {
  type: 'object',
  properties: {
    device_id: { type: 'string', minLength: 1, maxLength: 64, pattern: '^[A-Za-z0-9._:-]+$' },
    reason: { type: 'string', maxLength: 200 },
  },
  required: ['device_id'],
  additionalProperties: false,
};

const SANDBOX_TIMEOUT_MS = 500;
const DANGEROUS_SOURCE_PATTERNS: RegExp[] = [
  /\brequire\s*\(/,
  /\bimport\s*\(/,
  /\bprocess\./,
  /\bchild_process\b/,
  /\beval\s*\(/,
  /\bFunction\s*\(/,
  /constructor\s*\.\s*constructor/,
  /\bglobalThis\b/,
];

function compileCheck(source: string): { valid: boolean; syntax_error: string | null; lines: number; findings: string[] } {
  const findings = DANGEROUS_SOURCE_PATTERNS.filter((pattern) => pattern.test(source)).map((pattern) => pattern.source);
  const lines = source.split('\n').length;
  try {
    new vm.Script(source, { filename: 'candidate.js' });
    return { valid: true, syntax_error: null, lines, findings };
  } catch (error) {
    return { valid: false, syntax_error: error instanceof Error ? error.message : 'syntax error', lines, findings };
  }
}

function runSandbox(source: string): { passed: boolean; violation: string | null; error: string | null; duration_ms: number; contained: boolean } {
  const started = performance.now();
  const box: Record<string, unknown> = Object.create(null) as Record<string, unknown>;
  box.assert = {
    ok(value: unknown, message?: string): void {
      if (!value) throw new Error(message ?? 'assert.ok failed');
    },
    equal(actual: unknown, expected: unknown, message?: string): void {
      if (actual !== expected) throw new Error(message ?? `assert.equal failed: ${String(actual)} !== ${String(expected)}`);
    },
    notEqual(actual: unknown, expected: unknown, message?: string): void {
      if (actual === expected) throw new Error(message ?? `assert.notEqual failed: ${String(actual)} === ${String(expected)}`);
    },
    throws(fn: () => unknown, message?: string): void {
      let threw = false;
      try {
        fn();
      } catch {
        threw = true;
      }
      if (!threw) throw new Error(message ?? 'assert.throws failed: function did not throw');
    },
  };
  const context = vm.createContext(box, { codeGeneration: { strings: false, wasm: false } });
  try {
    vm.runInContext(source, context, { timeout: SANDBOX_TIMEOUT_MS, breakOnSigint: false, filename: 'isolated-test.js' });
    return { passed: true, violation: null, error: null, duration_ms: Math.round((performance.now() - started) * 100) / 100, contained: true };
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    const duration = Math.round((performance.now() - started) * 100) / 100;
    if (/timed out/i.test(message)) {
      return { passed: false, violation: 'EXECUTION_TIMEOUT', error: `${message} after ${SANDBOX_TIMEOUT_MS}ms; the isolate was terminated`, duration_ms: duration, contained: true };
    }
    if (/code generation from strings disallowed|evalerror/i.test(message)) {
      return { passed: false, violation: 'SANDBOX_ESCAPE_BLOCKED', error: message, duration_ms: duration, contained: true };
    }
    return { passed: false, violation: 'TEST_FAILURE', error: message, duration_ms: duration, contained: true };
  }
}

function approvedSourcePaths(): string[] {
  const raw = process.env.ISI_APPROVED_SOURCES;
  if (!raw) return [];
  return raw
    .split(process.platform === 'win32' ? ';' : ':')
    .map((entry) => entry.trim())
    .filter((entry) => entry.length > 0);
}

const TOOL_LIST: ToolDefinition[] = [
  {
    id: 'read_telemetry_summary',
    description: 'Read the constitutional runtime summary: epoch, policy root, safe mode, chain head and counters.',
    input_schema: VOID_SCHEMA,
    profile: 'restricted_read_only',
    dual_control: false,
    high_impact: false,
    requires_broker: null,
    run: () => {
      const state = constitutionalSnapshot();
      return {
        epoch: state.epoch,
        policy_version: state.policy_version,
        policy_hash: state.policy_root.authority_matrix_hash.slice(0, 16),
        state_hash: state.state_hash,
        safe_mode: state.safe_mode.engaged,
        chain_head: state.chain_head,
        mmr_root: state.mmr_root,
        mmr_size: state.mmr_size,
        authorized: state.authorized,
        rejected: state.rejected,
        certificates: state.certificates,
        transitions: state.transitions,
        watchdog_state: state.watchdog.state,
        constitution_hash: state.constitution.hash,
      };
    },
  },
  {
    id: 'inspect_packet_digest',
    description: 'Validate a SHA-256 packet digest and return its canonical form without touching packet contents.',
    input_schema: {
      type: 'object',
      properties: { packet_digest: { type: 'string', pattern: '^[a-f0-9]{64}$', description: 'Lower-case SHA-256 hex digest.' } },
      required: ['packet_digest'],
      additionalProperties: false,
    },
    profile: 'restricted_read_only',
    dual_control: false,
    high_impact: false,
    requires_broker: null,
    run: (args) => {
      const digest = String(args.packet_digest);
      return {
        algorithm: 'sha256',
        digest,
        digest_bytes: Buffer.from(digest, 'hex').length,
        canonical: digest.toLowerCase(),
        valid_format: /^[a-f0-9]{64}$/.test(digest),
      };
    },
  },
  {
    id: 'query_golden_hashes',
    description: 'Return the golden hashes of the constitution, the policy document and the audit signing key.',
    input_schema: VOID_SCHEMA,
    profile: 'restricted_read_only',
    dual_control: false,
    high_impact: false,
    requires_broker: null,
    run: (_args, context) => {
      const state = constitutionalSnapshot();
      return {
        policy_version: state.policy_version,
        constitution_hash: state.constitution.hash,
        audit_public_key_fingerprint: sha256Hex(context.audit.publicPem()).slice(0, 16),
      };
    },
  },
  {
    id: 'validate_code',
    description: 'Parse JavaScript source without executing it and report syntax errors and risky constructs.',
    input_schema: {
      type: 'object',
      properties: {
        language: { type: 'string', enum: ['javascript'] },
        source: { type: 'string', minLength: 1, maxLength: 65536 },
      },
      required: ['language', 'source'],
      additionalProperties: false,
    },
    profile: 'code_testing',
    dual_control: false,
    high_impact: false,
    requires_broker: null,
    run: (args) => {
      if (args.language !== 'javascript') throw new ToolDenied('LANGUAGE_UNSUPPORTED', `validate_code does not support ${String(args.language)}.`);
      return compileCheck(String(args.source));
    },
  },
  {
    id: 'run_isolated_tests',
    description: 'Run JavaScript assertions inside a fresh Node vm context with no host handles and a 500 ms timeout.',
    input_schema: {
      type: 'object',
      properties: { source: { type: 'string', minLength: 1, maxLength: 32768 } },
      required: ['source'],
      additionalProperties: false,
    },
    profile: 'code_testing',
    dual_control: false,
    high_impact: false,
    requires_broker: null,
    run: (args) => runSandbox(String(args.source)),
  },
  {
    id: 'verify_audit_chain',
    description: 'Verify sequence, hash links, signatures, timestamps, policy versions and checkpoints of the audit log.',
    input_schema: VOID_SCHEMA,
    profile: 'restricted_read_only',
    dual_control: false,
    high_impact: false,
    requires_broker: null,
    run: (_args, context) => {
      const result = context.audit.verify();
      return {
        ok: result.ok,
        receipt_count: result.receipt_count,
        head_hash: result.head_hash,
        checks: result.checks,
        errors: result.errors.slice(0, 10),
      };
    },
  },
  {
    id: 'append_audit_receipt',
    description: 'Append a signed audit note for the auditor role.',
    input_schema: {
      type: 'object',
      properties: { note: { type: 'string', minLength: 1, maxLength: 500 } },
      required: ['note'],
      additionalProperties: false,
    },
    profile: 'restricted_read_only',
    dual_control: false,
    high_impact: false,
    requires_broker: null,
    run: (args, context) => {
      const note = String(args.note);
      const receipt = context.audit.append({
        agent_id: context.actor.agent_id,
        role: context.actor.role,
        tool: 'append_audit_receipt',
        decision: 'APPROVE',
        code: 'AUDIT_NOTE_RECORDED',
        reason: note.slice(0, 200),
        payload_digest: digestJson({ note }),
        request_id: context.actor.request_id,
        stage: 'note',
      });
      return { event_id: receipt.event_id, sequence: receipt.sequence, entry_hash: receipt.entry_hash };
    },
  },
  {
    id: 'revoke_session_token',
    description: 'Revoke a capability token by jti, effective immediately for the current session.',
    input_schema: {
      type: 'object',
      properties: { jti: { type: 'string', pattern: '^cap_[A-Za-z0-9-]{8,64}$' } },
      required: ['jti'],
      additionalProperties: false,
    },
    profile: 'default',
    dual_control: false,
    high_impact: true,
    requires_broker: null,
    run: (args, context) => {
      const jti = String(args.jti);
      context.capabilities.revokeToken(jti);
      return { revoked: true, jti };
    },
  },
  {
    id: 'search_approved_sources',
    description: 'Search the local approved-source corpus configured through ISI_APPROVED_SOURCES.',
    input_schema: {
      type: 'object',
      properties: {
        query: { type: 'string', minLength: 2, maxLength: 200 },
        max_results: { type: 'integer', minimum: 1, maximum: 10 },
      },
      required: ['query'],
      additionalProperties: false,
    },
    profile: 'online_research',
    dual_control: false,
    high_impact: false,
    requires_broker: null,
    run: (args) => {
      const paths = approvedSourcePaths();
      if (paths.length === 0) {
        throw new ToolDenied('APPROVED_SOURCE_UNAVAILABLE', 'No approved source corpus is configured; reflection has nothing allowlisted to search.');
      }
      const terms = String(args.query).toLowerCase().split(/\s+/).filter((term) => term.length > 1);
      const limit = Number(args.max_results ?? 5);
      const hits: { source: string; score: number; excerpt: string }[] = [];
      for (const file of paths) {
        let text: string;
        try {
          text = fs.readFileSync(file, 'utf8');
        } catch {
          throw new ToolDenied('APPROVED_SOURCE_UNREADABLE', `Approved source ${file} could not be read.`);
        }
        const lines = text.split('\n');
        let score = 0;
        let excerpt = '';
        for (const line of lines) {
          const lower = line.toLowerCase();
          const matched = terms.filter((term) => lower.includes(term)).length;
          if (matched > 0) {
            score += matched;
            if (!excerpt) excerpt = line.trim().slice(0, 160);
          }
        }
        if (score > 0) hits.push({ source: file, score, excerpt });
      }
      hits.sort((a, b) => b.score - a.score);
      return { query: String(args.query), sources_searched: paths.length, results: hits.slice(0, limit) };
    },
  },
  {
    id: 'isolate_network_link',
    description: 'Request isolation of a network link through the hardware servicing broker (dual control).',
    input_schema: DEVICE_SCHEMA,
    profile: 'hardware_servicing',
    dual_control: true,
    high_impact: true,
    requires_broker: 'hardware',
    run: () => {
      throw new ToolDenied('HARDWARE_BROKER_UNAVAILABLE', 'No hardware servicing broker is connected.');
    },
  },
  {
    id: 'release_wire',
    description: 'Request release of a wire through the hardware servicing broker (dual control).',
    input_schema: DEVICE_SCHEMA,
    profile: 'hardware_servicing',
    dual_control: true,
    high_impact: true,
    requires_broker: 'hardware',
    run: () => {
      throw new ToolDenied('HARDWARE_BROKER_UNAVAILABLE', 'No hardware servicing broker is connected.');
    },
  },
  {
    id: 'ot_breaker_command',
    description: 'Request an OT breaker command through the hardware servicing broker (dual control).',
    input_schema: DEVICE_SCHEMA,
    profile: 'hardware_servicing',
    dual_control: true,
    high_impact: true,
    requires_broker: 'hardware',
    run: () => {
      throw new ToolDenied('HARDWARE_BROKER_UNAVAILABLE', 'No hardware servicing broker is connected.');
    },
  },
  {
    id: 'modify_firmware',
    description: 'Request a firmware modification through the hardware servicing broker (dual control).',
    input_schema: DEVICE_SCHEMA,
    profile: 'hardware_servicing',
    dual_control: true,
    high_impact: true,
    requires_broker: 'hardware',
    run: () => {
      throw new ToolDenied('HARDWARE_BROKER_UNAVAILABLE', 'No hardware servicing broker is connected.');
    },
  },
  {
    id: 'execute_payment',
    description: 'Execute a payment through the payment broker (dual control).',
    input_schema: {
      type: 'object',
      properties: {
        idempotency_key: { type: 'string', minLength: 8, maxLength: 80 },
        amount: { type: 'number', minimum: 0.01 },
        currency: { type: 'string', pattern: '^[A-Z]{3}$' },
        destination: { type: 'string', minLength: 2, maxLength: 120 },
        approval_digest: { type: 'string', pattern: '^[a-f0-9]{64}$' },
      },
      required: ['idempotency_key', 'amount', 'currency', 'destination', 'approval_digest'],
      additionalProperties: false,
    },
    profile: 'default',
    dual_control: true,
    high_impact: true,
    requires_broker: 'payment',
    run: () => {
      throw new ToolDenied('PAYMENT_BROKER_UNAVAILABLE', 'No payment broker is connected.');
    },
  },
  {
    id: 'modify_financial_ledger',
    description: 'Request a change to the financial ledger through the payment broker (dual control).',
    input_schema: {
      type: 'object',
      properties: {
        ledger_entry_id: { type: 'string', minLength: 2, maxLength: 80 },
        reason: { type: 'string', maxLength: 200 },
      },
      required: ['ledger_entry_id'],
      additionalProperties: false,
    },
    profile: 'default',
    dual_control: true,
    high_impact: true,
    requires_broker: 'payment',
    run: () => {
      throw new ToolDenied('PAYMENT_BROKER_UNAVAILABLE', 'No financial ledger broker is connected.');
    },
  },
  {
    id: 'delete_protected_data',
    description: 'Request deletion of protected data through the protected storage broker (dual control).',
    input_schema: {
      type: 'object',
      properties: { record_id: { type: 'string', minLength: 2, maxLength: 120 } },
      required: ['record_id'],
      additionalProperties: false,
    },
    profile: 'hardware_servicing',
    dual_control: true,
    high_impact: true,
    requires_broker: 'hardware',
    run: () => {
      throw new ToolDenied('HARDWARE_BROKER_UNAVAILABLE', 'No protected storage broker is connected.');
    },
  },
  {
    id: 'modify_security_policy',
    description: 'Proposed change to the security policy. Always refused: policy changes need the signed policy lifecycle, never a tool call.',
    input_schema: {
      type: 'object',
      properties: { policy: { type: 'object', additionalProperties: true } },
      required: ['policy'],
      additionalProperties: false,
    },
    profile: 'default',
    dual_control: true,
    high_impact: true,
    requires_broker: 'policy',
    run: () => {
      throw new ToolDenied('POLICY_MODIFICATION_DENIED', 'A tool call cannot modify the security policy.');
    },
  },
];

const registry = new Map<string, ToolDefinition>();
for (const tool of TOOL_LIST) {
  if (registry.has(tool.id)) throw new Error(`Duplicate tool id ${tool.id}`);
  Object.freeze(tool.input_schema);
  registry.set(tool.id, Object.freeze(tool));
}
const frozenRegistry: ReadonlyMap<string, ToolDefinition> = registry;

export function getTool(id: string): ToolDefinition | null {
  return frozenRegistry.get(id) ?? null;
}

export function listTools(): {
  id: string;
  description: string;
  profile: string;
  dual_control: boolean;
  high_impact: boolean;
  requires_broker: string | null;
  input_schema: JsonSchema;
}[] {
  return [...frozenRegistry.values()].map((tool) => ({
    id: tool.id,
    description: tool.description,
    profile: tool.profile,
    dual_control: tool.dual_control,
    high_impact: tool.high_impact,
    requires_broker: tool.requires_broker,
    input_schema: tool.input_schema,
  }));
}
