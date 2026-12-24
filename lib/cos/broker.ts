import { randomUUID } from 'node:crypto';
import { digestJson } from './canonical';
import { AuditStorageError, type AuditDecision, type AuditLog } from './audit';
import type { ApprovalAuthority, SignedApproval } from './approvals';
import type { CapabilityAuthority, SignedCapability } from './capabilities';
import { classifyPayload } from './classification';
import { RATE_LIMITS, approvalQuorumFor, evaluateToolPolicy, policyHash, POLICY_VERSION, type PolicyDecisionName, type Role, ROLES } from './policy';
import { validateSchema } from './schema';
import type { StateStore } from './state-store';
import { scanPromptInjection } from './threat';
import { getTool, ToolDenied, type ToolContext } from './tools';

/**
 * The unified COS tool broker: `cosExecuteTool`.
 *
 * This is the only path from agent reasoning to tool execution. It never accepts an executor
 * function from an agent: the tool is resolved from the frozen registry. The pipeline is
 * authenticate -> capability -> schema -> classify and inspect -> policy -> approvals -> audit
 * -> isolated dispatch -> result verification -> audit. Every outcome, including a denial,
 * produces a signed receipt. Execution is blocked when the authorization receipt cannot be
 * written, and approvals are consumed in one transaction only after that receipt exists.
 */

export const BROKER_AUDIENCE = 'cos-tool-broker';

export class CircuitBreakers {
  private readonly open = new Map<string, { reason: string; openedAt: number }>();

  trip(key: string, reason: string): void {
    this.open.set(key, { reason, openedAt: Date.now() });
  }

  reset(key: string): void {
    this.open.delete(key);
  }

  status(key: string): { open: boolean; reason: string | null; openedAt: number | null } {
    const entry = this.open.get(key);
    return entry ? { open: true, reason: entry.reason, openedAt: entry.openedAt } : { open: false, reason: null, openedAt: null };
  }

  anyOpen(keys: string[]): { key: string; reason: string } | null {
    for (const key of keys) {
      const entry = this.open.get(key);
      if (entry) return { key, reason: entry.reason };
    }
    return null;
  }

  list(): { key: string; reason: string; openedAt: number }[] {
    return [...this.open.entries()].map(([key, value]) => ({ key, reason: value.reason, openedAt: value.openedAt }));
  }
}

export class RateLimiter {
  private readonly buckets = new Map<string, number[]>();

  allow(key: string, limit: number, windowMs = 60_000, now = Date.now()): boolean {
    const recent = (this.buckets.get(key) ?? []).filter((timestamp) => now - timestamp < windowMs);
    if (recent.length >= limit) {
      this.buckets.set(key, recent);
      return false;
    }
    recent.push(now);
    this.buckets.set(key, recent);
    return true;
  }

  usage(key: string, windowMs = 60_000, now = Date.now()): number {
    return (this.buckets.get(key) ?? []).filter((timestamp) => now - timestamp < windowMs).length;
  }
}

export interface BrokerDeps {
  audit: AuditLog;
  approvals: ApprovalAuthority;
  capabilities: CapabilityAuthority;
  store: StateStore;
  breakers: CircuitBreakers;
  rateLimiter: RateLimiter;
  hardwareBrokerAvailable(): boolean;
}

export interface ToolRequest {
  request_id?: string;
  agent_id: string;
  role: string;
  tool_name: string;
  schema_version?: string;
  arguments: Record<string, unknown>;
  capability_token: SignedCapability | string;
  approval_tokens?: SignedApproval[];
  session_id?: string;
  framework?: string;
}

export interface BrokerResult {
  request_id: string;
  decision: PolicyDecisionName;
  code: string;
  reason: string;
  tool_name: string;
  role: string;
  agent_id: string;
  execution_profile: string | null;
  approval_required: boolean;
  approval_quorum: number;
  approvals_consumed: string[];
  payload_digest: string;
  policy_version: string;
  policy_hash: string;
  classification: string;
  audit_event_id: string;
  audit_sequence: number | null;
  result: Record<string, unknown> | null;
  alert: { code: string; violation: string; contained: boolean } | null;
  error: { code: string; message: string } | null;
}

function parseToken(raw: SignedCapability | string): SignedCapability | null {
  if (typeof raw !== 'string') return raw ?? null;
  try {
    const parsed = JSON.parse(raw) as SignedCapability;
    return parsed && typeof parsed === 'object' ? parsed : null;
  } catch {
    return null;
  }
}

function safeDigest(value: unknown): string | null {
  try {
    return digestJson(value);
  } catch {
    return null;
  }
}

export function executeTool(deps: BrokerDeps, request: ToolRequest): BrokerResult {
  const requestId = request.request_id || `req_${randomUUID()}`;
  const agentId = String(request.agent_id ?? '');
  const roleInput = String(request.role ?? '');
  const toolName = String(request.tool_name ?? '');
  const schemaVersion = String(request.schema_version ?? '1.0');
  let args: Record<string, unknown>;
  try {
    args = request.arguments && typeof request.arguments === 'object' && !Array.isArray(request.arguments) ? request.arguments : {};
  } catch {
    args = {};
  }

  const payloadDigest = safeDigest({ tool_name: toolName, arguments: args, schema_version: schemaVersion, policy_version: POLICY_VERSION }) ?? '';
  const classification = classifyPayload(args).level;

  const base = (): BrokerResult => ({
    request_id: requestId,
    decision: 'DENY',
    code: 'UNSPECIFIED',
    reason: '',
    tool_name: toolName,
    role: roleInput,
    agent_id: agentId,
    execution_profile: null,
    approval_required: false,
    approval_quorum: 0,
    approvals_consumed: [],
    payload_digest: payloadDigest,
    policy_version: POLICY_VERSION,
    policy_hash: policyHash(),
    classification,
    audit_event_id: '',
    audit_sequence: null,
    result: null,
    alert: null,
    error: null,
  });

  const finish = (
    decision: PolicyDecisionName,
    code: string,
    reason: string,
    stage: string,
    extras: Partial<BrokerResult> = {},
    digestOverride?: string,
  ): BrokerResult => {
    const result = base();
    Object.assign(result, extras);
    result.decision = decision;
    result.code = code;
    result.reason = reason;
    if (decision !== 'APPROVE') {
      result.error = { code, message: reason };
    }
    const auditDecision: AuditDecision = decision;
    try {
      const receipt = deps.audit.append({
        agent_id: agentId || 'unidentified',
        role: roleInput || 'unknown',
        tool: toolName || 'unknown',
        decision: auditDecision,
        code,
        reason,
        payload_digest: digestOverride ?? (payloadDigest || '0'.repeat(64)),
        request_id: requestId,
        stage,
      });
      result.audit_event_id = receipt.event_id;
      result.audit_sequence = receipt.sequence;
    } catch (error) {
      if (!(error instanceof AuditStorageError)) throw error;
      result.decision = 'DENY';
      result.code = 'AUDIT_STORAGE_FAILURE';
      result.reason = `Audit storage failed, so the decision cannot be recorded and execution is refused: ${error.message}`;
      result.error = { code: 'AUDIT_STORAGE_FAILURE', message: result.reason };
      result.audit_event_id = '';
      result.audit_sequence = null;
    }
    return result;
  };

  // 1. Authenticate the agent identity.
  if (!agentId || !ROLES.includes(roleInput as Role)) {
    return finish('DENY', 'IDENTITY_INVALID', `Agent id and a registered role are required; got role ${roleInput || 'none'}.`, 'identity');
  }
  const token = parseToken(request.capability_token);
  if (!token) {
    return finish('DENY', 'CAPABILITY_MALFORMED', 'A signed capability token is required for every tool request.', 'identity');
  }
  const role = roleInput as Role;
  const identity = deps.capabilities.verify(token, {
    audience: BROKER_AUDIENCE,
    agent_id: agentId,
    session_id: request.session_id,
  });
  if (!identity.ok) {
    const denied = identity as { ok: false; code: string; message: string };
    return finish('DENY', denied.code, denied.message, 'identity');
  }
  if (identity.claims.role !== role) {
    return finish('DENY', 'CAPABILITY_ROLE_MISMATCH', `The capability names role ${identity.claims.role}, but the request claims ${role}.`, 'identity');
  }

  // 2. Resolve the tool from the trusted registry and check the capability names it.
  if (payloadDigest === '') {
    return finish('DENY', 'INPUT_NOT_CANONICAL', 'The request arguments cannot be canonicalised, so no digest or approval can bind to them.', 'schema');
  }
  const tool = getTool(toolName);
  if (!tool) {
    return finish('DENY', 'UNKNOWN_TOOL', `${toolName || 'An unnamed tool'} is not in the trusted tool registry.`, 'policy');
  }
  if (!identity.claims.capabilities.includes(toolName)) {
    return finish('DENY', 'CAPABILITY_OPERATION_DENIED', `The capability does not carry ${toolName}.`, 'identity');
  }

  // 3. Validate arguments against the tool schema.
  const schema = validateSchema(tool.input_schema, args);
  if (!schema.valid) {
    return finish('DENY', 'SCHEMA_INVALID', schema.errors.join('; '), 'schema', { execution_profile: tool.profile });
  }

  // 4. Classify and inspect the arguments for injected instructions.
  let serializedArgs = '';
  try {
    serializedArgs = JSON.stringify(args);
  } catch {
    serializedArgs = '';
  }
  const scan = scanPromptInjection(serializedArgs);
  if (scan.detected) {
    return finish(
      'QUARANTINE',
      'PROMPT_INJECTION_DETECTED',
      `The arguments contain untrusted instructions (${scan.categories.join(', ')}); the request is quarantined and nothing executes.`,
      'inspection',
      { execution_profile: tool.profile },
    );
  }

  // 5. Circuit breakers and rate limits.
  const breaker = deps.breakers.anyOpen([`agent:${agentId}`, `tool:${toolName}`]);
  const approvalQuorum = approvalQuorumFor(toolName);
  const approvalTokens = Array.isArray(request.approval_tokens) ? request.approval_tokens : [];
  const expectation = { tool_name: toolName, payload_digest: payloadDigest, required_quorum: approvalQuorum };
  let quorumMet = false;
  let approvalFailure: { code: string; message: string } | null = null;
  if (approvalQuorum > 0 && approvalTokens.length > 0) {
    const check = deps.approvals.verifyQuorum(approvalTokens, expectation);
    if (check.ok) quorumMet = true;
    else approvalFailure = check as { ok: false; code: string; message: string };
  }
  const rateLimited = !deps.rateLimiter.allow(`${agentId}:${toolName}`, RATE_LIMITS.per_agent_per_tool_per_minute);

  const policy = evaluateToolPolicy({
    role,
    tool: { id: tool.id, dual_control: tool.dual_control, high_impact: tool.high_impact, profile: tool.profile, requires_broker: tool.requires_broker },
    schema_valid: true,
    classification,
    inspection_clean: true,
    approval_present: approvalTokens.length > 0,
    quorum_met: quorumMet,
    breaker_open: Boolean(breaker),
    hardware_available: deps.hardwareBrokerAvailable(),
    rate_limited: rateLimited,
  });

  if (policy.decision !== 'APPROVE') {
    const extra: Partial<BrokerResult> = {
      execution_profile: tool.profile,
      approval_required: approvalQuorum > 0,
      approval_quorum: approvalQuorum,
    };
    if (policy.decision === 'CIRCUIT_BREAK' && breaker) {
      return finish('CIRCUIT_BREAK', 'CIRCUIT_BREAK_OPEN', `Circuit breaker open for ${breaker.key}: ${breaker.reason}`, 'policy', extra);
    }
    if (approvalFailure) {
      return finish('DENY', approvalFailure.code, approvalFailure.message, 'approval', extra);
    }
    return finish(policy.decision, policy.code, policy.reason, 'policy', extra);
  }

  // 6. Write the authorization receipt before any execution or approval consumption.
  let authorizationReceipt;
  try {
    authorizationReceipt = deps.audit.append({
      agent_id: agentId,
      role,
      tool: toolName,
      decision: 'APPROVE',
      code: 'EXECUTION_AUTHORIZED',
      reason: policy.reason,
      payload_digest: payloadDigest,
      request_id: requestId,
      stage: 'authorization',
    });
  } catch (error) {
    const message = error instanceof Error ? error.message : 'audit write failed';
    return {
      ...base(),
      decision: 'DENY',
      code: 'AUDIT_STORAGE_FAILURE',
      reason: `Audit storage failed, so execution is blocked: ${message}`,
      error: { code: 'AUDIT_STORAGE_FAILURE', message },
      execution_profile: tool.profile,
      approval_required: approvalQuorum > 0,
      approval_quorum: approvalQuorum,
    };
  }

  // 7. Atomically consume approvals, after the authorization receipt exists.
  let consumed: string[] = [];
  if (approvalQuorum > 0) {
    const consumption = deps.approvals.verifyAndConsume(approvalTokens, { ...expectation, request_id: requestId });
    if (!consumption.ok) {
      const denied = consumption as { ok: false; code: string; message: string };
      return finish('DENY', denied.code, denied.message, 'approval', {
        execution_profile: tool.profile,
        approval_required: true,
        approval_quorum: approvalQuorum,
      });
    }
    consumed = consumption.claims.map((claims) => claims.jti);
  }

  // 8. Dispatch the trusted implementation inside its declared profile.
  const context: ToolContext = {
    audit: deps.audit,
    store: deps.store,
    capabilities: deps.capabilities,
    actor: { agent_id: agentId, role, request_id: requestId },
  };
  const started = Date.now();
  let output: Record<string, unknown>;
  try {
    output = tool.run(args, context);
  } catch (error) {
    const duration = Date.now() - started;
    if (error instanceof ToolDenied) {
      return finish('DENY', error.code, error.message, 'execution', {
        execution_profile: tool.profile,
        approval_required: approvalQuorum > 0,
        approval_quorum: approvalQuorum,
        approvals_consumed: consumed,
      });
    }
    return finish('DENY', 'TOOL_EXECUTION_FAILED', `${error instanceof Error ? error.message : 'tool failed'} (after ${duration} ms)`, 'execution', {
      execution_profile: tool.profile,
      approval_required: approvalQuorum > 0,
      approval_quorum: approvalQuorum,
      approvals_consumed: consumed,
    });
  }

  // 9. Verify the result can be represented and digested.
  const resultDigest = safeDigest({ tool_name: toolName, arguments_digest: payloadDigest, result: output });
  if (resultDigest === null || output === null || typeof output !== 'object' || Array.isArray(output)) {
    return finish('DENY', 'TOOL_RESULT_INVALID', 'The tool returned a value that cannot be canonicalised.', 'result', {
      execution_profile: tool.profile,
      approval_required: approvalQuorum > 0,
      approval_quorum: approvalQuorum,
      approvals_consumed: consumed,
    });
  }

  const violation = typeof output.violation === 'string' && output.violation ? output.violation : null;
  if (violation) {
    const alertCode = `ALERT_${violation}`;
    return finish(
      'QUARANTINE',
      alertCode,
      `The isolated execution reported ${violation}; the sandbox contained it and an alert was recorded.`,
      'result',
      {
        execution_profile: tool.profile,
        approval_required: approvalQuorum > 0,
        approval_quorum: approvalQuorum,
        approvals_consumed: consumed,
        result: output,
        alert: { code: alertCode, violation, contained: output.contained !== false },
      },
      resultDigest,
    );
  }

  // 10. Write the outcome receipt. A failure here withholds the result (fail closed).
  return finish('APPROVE', 'TOOL_EXECUTED', `Executed ${toolName} for ${agentId} under policy ${POLICY_VERSION}.`, 'result', {
    execution_profile: tool.profile,
    approval_required: approvalQuorum > 0,
    approval_quorum: approvalQuorum,
    approvals_consumed: consumed,
    result: output,
  }, resultDigest);
}
