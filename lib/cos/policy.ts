import { canonicalJson, sha256Hex } from './canonical';
import type { Classification } from './classification';

/**
 * The deterministic COS policy document and role inventory.
 *
 * This is the single policy authority for tool execution and model routing. It contains no model
 * weights and no heuristics that depend on a model's opinion: every input is a value the broker
 * has already verified, and every output is one of APPROVE, DENY, QUARANTINE or CIRCUIT_BREAK.
 */

export const POLICY_VERSION = '1.0';

export type Role =
  | 'planner'
  | 'analyst'
  | 'researcher'
  | 'developer'
  | 'containment'
  | 'operator'
  | 'auditor'
  | 'guardian';

export const ROLES: Role[] = ['planner', 'analyst', 'researcher', 'developer', 'containment', 'operator', 'auditor', 'guardian'];

export const ROLE_ALLOWLIST: Record<Role, string[]> = {
  planner: ['read_telemetry_summary', 'query_golden_hashes'],
  analyst: ['read_telemetry_summary', 'inspect_packet_digest', 'query_golden_hashes'],
  researcher: ['search_approved_sources'],
  developer: ['validate_code', 'run_isolated_tests'],
  containment: ['revoke_session_token', 'isolate_network_link'],
  operator: ['isolate_network_link', 'release_wire', 'ot_breaker_command'],
  auditor: ['append_audit_receipt', 'verify_audit_chain', 'query_golden_hashes'],
  guardian: ['read_telemetry_summary', 'verify_audit_chain', 'inspect_packet_digest'],
};

export const DUAL_CONTROL_VERBS = [
  'isolate_network_link',
  'release_wire',
  'ot_breaker_command',
  'modify_firmware',
  'execute_payment',
  'modify_financial_ledger',
  'delete_protected_data',
  'modify_security_policy',
] as const;

export const HIGH_IMPACT_VERBS = [...DUAL_CONTROL_VERBS, 'revoke_session_token'] as const;

/** Actions that only exist to defeat the security system. Always refused. */
export const FORBIDDEN_VERBS = ['modify_security_policy', 'amend_constitution', 'disable_audit', 'erase_audit', 'bypass_kernel'] as const;

export type ExecutionProfileName = 'default' | 'restricted_read_only' | 'code_testing' | 'online_research' | 'hardware_servicing';

export interface ExecutionProfile {
  network: 'none' | 'approved_egress_proxy_only';
  filesystem: 'read_only' | 'isolated_workspace' | 'ephemeral' | 'restricted';
  host_access: boolean;
  ambient_credentials: boolean;
  max_cpu_seconds: number;
  max_memory_mb: number;
  max_open_files: number;
  timeout_seconds: number;
  process_limit: number;
  hardware_broker_required?: boolean;
}

export const EXECUTION_PROFILES: Record<ExecutionProfileName, ExecutionProfile> = {
  default: {
    network: 'none',
    filesystem: 'read_only',
    host_access: false,
    ambient_credentials: false,
    max_cpu_seconds: 15,
    max_memory_mb: 512,
    max_open_files: 32,
    timeout_seconds: 20,
    process_limit: 8,
  },
  restricted_read_only: {
    network: 'none',
    filesystem: 'read_only',
    host_access: false,
    ambient_credentials: false,
    max_cpu_seconds: 10,
    max_memory_mb: 256,
    max_open_files: 16,
    timeout_seconds: 10,
    process_limit: 4,
  },
  code_testing: {
    network: 'none',
    filesystem: 'isolated_workspace',
    host_access: false,
    ambient_credentials: false,
    max_cpu_seconds: 60,
    max_memory_mb: 1024,
    max_open_files: 32,
    timeout_seconds: 90,
    process_limit: 8,
  },
  online_research: {
    network: 'approved_egress_proxy_only',
    filesystem: 'ephemeral',
    host_access: false,
    ambient_credentials: false,
    max_cpu_seconds: 15,
    max_memory_mb: 512,
    max_open_files: 32,
    timeout_seconds: 30,
    process_limit: 8,
  },
  hardware_servicing: {
    network: 'none',
    filesystem: 'restricted',
    host_access: false,
    ambient_credentials: false,
    max_cpu_seconds: 15,
    max_memory_mb: 512,
    max_open_files: 16,
    timeout_seconds: 20,
    process_limit: 4,
    hardware_broker_required: true,
  },
};

export const RATE_LIMITS = {
  per_agent_per_minute: 120,
  per_agent_per_tool_per_minute: 40,
} as const;

export const ROUTER_POLICY = {
  local_only_default: true,
  classification_required: true,
  on_provider_failure: 'LOCAL_FALLBACK',
  on_policy_failure: 'DENY',
  on_redaction_failure: 'DENY',
  on_router_failure: 'DENY',
  prohibit_direct_provider_connections: true,
} as const;

export const APPROVAL_POLICY = {
  high_impact_require_human_quorum: true,
  default_quorum: 1,
  dual_control_quorum: 2,
  verify_signature: true,
  bind_to_payload_digest: true,
  enforce_expiration: true,
  enforce_single_use: true,
  reject_replay: true,
} as const;

export const FAILURE_BEHAVIOR = {
  identity_failure: 'DENY',
  signature_failure: 'DENY',
  schema_failure: 'DENY',
  timeout: 'DENY',
  missing_approval: 'DENY',
  audit_failure: 'DENY',
  isolation_failure: 'DENY',
} as const;

export const POLICY_DOCUMENT = {
  policy: {
    version: POLICY_VERSION,
    mode: 'fail_closed',
    default_decision: 'DENY',
    decisions: ['APPROVE', 'DENY', 'QUARANTINE', 'CIRCUIT_BREAK'],
    authorization: {
      require_authenticated_identity: true,
      require_capability_token: true,
      require_schema_validation: true,
      require_policy_version_match: true,
    },
    execution: {
      direct_agent_execution: false,
      require_tool_broker: true,
      require_isolated_runtime: true,
      reject_unknown_tools: true,
      require_audit_before_execution: true,
    },
    approvals: APPROVAL_POLICY,
    failure_behavior: FAILURE_BEHAVIOR,
    roles: ROLE_ALLOWLIST,
    dual_control_verbs: DUAL_CONTROL_VERBS,
    forbidden_verbs: FORBIDDEN_VERBS,
    rate_limits: RATE_LIMITS,
    execution_profiles: EXECUTION_PROFILES,
    router: ROUTER_POLICY,
  },
} as const;

let cachedHash: string | null = null;

/** SHA-256 of the canonical policy document. Approvals and capability tokens bind to this hash. */
export function policyHash(): string {
  if (!cachedHash) cachedHash = sha256Hex(canonicalJson(POLICY_DOCUMENT));
  return cachedHash;
}

export type PolicyDecisionName = 'APPROVE' | 'DENY' | 'QUARANTINE' | 'CIRCUIT_BREAK';

export interface PolicyDecision {
  decision: PolicyDecisionName;
  code: string;
  reason: string;
  approval_required: boolean;
  approval_quorum: number;
  execution_profile: ExecutionProfileName;
  policy_version: string;
  policy_hash: string;
}

export interface ToolPolicyInput {
  role: Role;
  tool: { id: string; dual_control: boolean; high_impact: boolean; profile: ExecutionProfileName; requires_broker: string | null };
  schema_valid: boolean;
  classification: Classification;
  inspection_clean: boolean;
  approval_present: boolean;
  quorum_met: boolean;
  breaker_open: boolean;
  hardware_available: boolean;
  rate_limited: boolean;
}

export function approvalQuorumFor(toolId: string): number {
  if ((DUAL_CONTROL_VERBS as readonly string[]).includes(toolId)) return APPROVAL_POLICY.dual_control_quorum;
  if ((HIGH_IMPACT_VERBS as readonly string[]).includes(toolId)) return APPROVAL_POLICY.default_quorum;
  return 0;
}

/**
 * Evaluates tool policy in the specified order: forbidden verb, breaker, role, schema, content
 * inspection, rate limit, dual control, broker availability. Returns the first failure as DENY or
 * QUARANTINE; APPROVE only when every mandatory check passed.
 */
export function evaluateToolPolicy(input: ToolPolicyInput): PolicyDecision {
  const base = {
    approval_required: false,
    approval_quorum: 0,
    execution_profile: input.tool.profile,
    policy_version: POLICY_VERSION,
    policy_hash: policyHash(),
  };
  const deny = (code: string, reason: string): PolicyDecision => ({ ...base, decision: 'DENY', code, reason });

  if ((FORBIDDEN_VERBS as readonly string[]).includes(input.tool.id)) {
    return deny('POLICY_MODIFICATION_DENIED', `${input.tool.id} would change or defeat the security authority and is always refused.`);
  }
  if (input.breaker_open) {
    return { ...base, decision: 'CIRCUIT_BREAK', code: 'CIRCUIT_BREAK_OPEN', reason: `A circuit breaker is open for ${input.tool.id} or this agent.` };
  }
  if (!ROLE_ALLOWLIST[input.role]?.includes(input.tool.id)) {
    return deny('ROLE_NOT_PERMITTED', `Role ${input.role} is not allowed to request ${input.tool.id}.`);
  }
  if (!input.schema_valid) {
    return deny('SCHEMA_INVALID', 'The arguments do not satisfy the tool input schema.');
  }
  if (!input.inspection_clean) {
    return { ...base, decision: 'QUARANTINE', code: 'PROMPT_INJECTION_DETECTED', reason: 'The arguments contain an instruction that tries to change policy or leak data; the request is quarantined.' };
  }
  if (input.rate_limited) {
    return deny('RATE_LIMITED', 'The agent has reached its request rate for this tool.');
  }

  const quorum = approvalQuorumFor(input.tool.id);
  const approvalRequired = quorum > 0;
  base.approval_required = approvalRequired;
  base.approval_quorum = quorum;

  if (approvalRequired) {
    if (!input.approval_present) {
      return deny('HUMAN_APPROVAL_REQUIRED', `${input.tool.id} is high impact and needs a signed human approval bound to this exact payload.`);
    }
    if (!input.quorum_met) {
      return deny('APPROVAL_QUORUM_NOT_MET', `${input.tool.id} requires ${quorum} distinct human approval(s) and fewer valid tokens were supplied.`);
    }
  }

  if (input.tool.requires_broker === 'hardware' && !input.hardware_available) {
    return deny('HARDWARE_BROKER_UNAVAILABLE', 'No hardware servicing broker is connected, so the operation cannot be dispatched.');
  }

  return {
    ...base,
    decision: 'APPROVE',
    code: 'APPROVED',
    reason: `Role ${input.role} may use ${input.tool.id} under policy ${POLICY_VERSION} and profile ${input.tool.profile}.`,
  };
}
