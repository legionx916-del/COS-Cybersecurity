import { randomUUID } from 'node:crypto';
import { digestJson } from './canonical';
import { classifyPayload, localPermitted, onlinePermitted, type Classification } from './classification';
import { authorizeEgress, redactPayload, type EgressDecision } from './egress';
import { INFERENCE_OPERATION, type CapabilityAuthority, type SignedCapability } from './capabilities';
import { POLICY_VERSION, ROLES, ROUTER_POLICY, policyHash, type Role } from './policy';
import type { AuditLog, AuditDecision } from './audit';

/**
 * The unified model router gate.
 *
 * Every inference request, from CrewAI, AutoGen, Swarm or a direct agent, must pass this gate.
 * Workers never call a provider directly: a worker presenting provider credentials or asking to
 * bypass the router is denied. The router classifies the task, re-validates the agent's
 * capability, and decides local or online. Online requires an allowlisted host, explicit
 * authorisation for anything above PUBLIC, a clean redaction pass and a healthy provider. A
 * provider outage may fall back to local inference when the classification permits local work; a
 * policy, redaction or egress refusal never falls back and is always a denial.
 */

export const ROUTER_AUDIENCE = 'isi-router';

export type ProviderKind = 'local' | 'online';
export type ProviderHealthStatus = 'UP' | 'DOWN' | 'TIMEOUT' | 'UNKNOWN';
export type RouteDecisionName = 'APPROVE' | 'DENY';
export type RouteName = 'LOCAL' | 'ONLINE' | 'NONE';

export interface ProviderDescriptor {
  id: string;
  kind: ProviderKind;
  host: string;
  port: number;
  model: string;
  credential_env: string | null;
  offline_available: boolean;
}

export const LOCAL_PROVIDER: ProviderDescriptor = {
  id: 'ollama_primary',
  kind: 'local',
  host: '127.0.0.1',
  port: 11434,
  model: 'llama3.1:8b',
  credential_env: null,
  offline_available: true,
};

export const ONLINE_PROVIDERS: ProviderDescriptor[] = [
  { id: 'openai', kind: 'online', host: 'api.openai.com', port: 443, model: 'approved-online-model', credential_env: 'OPENAI_API_KEY', offline_available: false },
  { id: 'anthropic', kind: 'online', host: 'api.anthropic.com', port: 443, model: 'approved-online-model', credential_env: 'ANTHROPIC_API_KEY', offline_available: false },
  { id: 'gemini', kind: 'online', host: 'generativelanguage.googleapis.com', port: 443, model: 'approved-online-model', credential_env: 'GEMINI_API_KEY', offline_available: false },
];

export class ProviderHealth {
  private readonly statuses = new Map<string, { status: ProviderHealthStatus; checkedAt: number; detail: string }>();

  set(id: string, status: ProviderHealthStatus, detail = ''): void {
    this.statuses.set(id, { status, checkedAt: Date.now(), detail });
  }

  get(id: string): { status: ProviderHealthStatus; checkedAt: number | null; detail: string } {
    const entry = this.statuses.get(id);
    return entry ? { ...entry } : { status: 'UNKNOWN', checkedAt: null, detail: 'No health probe result recorded.' };
  }

  snapshot(): Record<string, { status: ProviderHealthStatus; checkedAt: number | null; detail: string }> {
    const out: Record<string, { status: ProviderHealthStatus; checkedAt: number | null; detail: string }> = {};
    for (const provider of [LOCAL_PROVIDER, ...ONLINE_PROVIDERS]) out[provider.id] = this.get(provider.id);
    return out;
  }
}

export interface RouteRequest {
  request_id?: string;
  agent_id: string;
  role: string;
  framework?: string;
  capability_token: SignedCapability | string;
  task_text: string;
  claimed_classification?: Classification;
  prefer?: 'local' | 'online' | 'auto';
  provider_id?: string;
  explicit_online_authorization?: boolean;
  direct_provider_access?: boolean;
  session_id?: string;
}

export interface RouteResult {
  request_id: string;
  decision: RouteDecisionName;
  route: RouteName;
  code: string;
  reason: string;
  framework: string;
  provider: { id: string; kind: ProviderKind; host: string; port: number; model: string } | null;
  classification: Classification;
  classification_reasons: string[];
  redaction: { applied: boolean; findings: number; bytes: number; digest: string | null } | null;
  egress: EgressDecision | null;
  fallback: string | null;
  policy_version: string;
  policy_hash: string;
  payload_digest: string;
  audit_event_id: string;
  audit_sequence: number | null;
  error: { code: string; message: string } | null;
}

export interface RouterDeps {
  audit: AuditLog;
  capabilities: CapabilityAuthority;
  health: ProviderHealth;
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

function providerById(id: string): ProviderDescriptor | null {
  return [...ONLINE_PROVIDERS, LOCAL_PROVIDER].find((provider) => provider.id === id) ?? null;
}

function providerConfigured(provider: ProviderDescriptor): boolean {
  if (provider.kind === 'local') return true;
  if (!provider.credential_env) return false;
  return Boolean(process.env[provider.credential_env]);
}

export function routerStatus(health: ProviderHealth): {
  policy_version: string;
  policy_hash: string;
  local_only_default: boolean;
  providers: (ProviderDescriptor & { health: string; configured: boolean })[];
  allowlist: { host: string; port: number }[];
} {
  const allowlist = ONLINE_PROVIDERS.map((provider) => ({ host: provider.host, port: provider.port }));
  const providers = [LOCAL_PROVIDER, ...ONLINE_PROVIDERS].map((provider) => ({
    ...provider,
    health: health.get(provider.id).status,
    configured: providerConfigured(provider),
  }));
  return {
    policy_version: POLICY_VERSION,
    policy_hash: policyHash(),
    local_only_default: ROUTER_POLICY.local_only_default,
    providers,
    allowlist,
  };
}

export function authorizeRoute(deps: RouterDeps, request: RouteRequest): RouteResult {
  const requestId = request.request_id || `rte_${randomUUID()}`;
  const agentId = String(request.agent_id ?? '');
  const roleInput = String(request.role ?? '');
  const framework = String(request.framework ?? 'direct');
  const taskText = String(request.task_text ?? '');

  const classificationInfo = classifyPayload(taskText, request.claimed_classification);
  const classification = classificationInfo.level;
  let payloadDigest = '';
  try {
    payloadDigest = digestJson({ task: taskText, classification, agent_id: agentId });
  } catch {
    payloadDigest = '';
  }

  const result = (decision: RouteDecisionName, route: RouteName, code: string, reason: string, extras: Partial<RouteResult> = {}): RouteResult => {
    const out: RouteResult = {
      request_id: requestId,
      decision,
      route,
      code,
      reason,
      framework,
      provider: null,
      classification,
      classification_reasons: classificationInfo.reasons,
      redaction: null,
      egress: null,
      fallback: null,
      policy_version: POLICY_VERSION,
      policy_hash: policyHash(),
      payload_digest: payloadDigest,
      audit_event_id: '',
      audit_sequence: null,
      error: decision === 'APPROVE' ? null : { code, message: reason },
    };
    Object.assign(out, extras);
    const auditDecision: AuditDecision = decision;
    try {
      const receipt = deps.audit.append({
        agent_id: agentId || 'unidentified',
        role: roleInput || 'unknown',
        tool: 'inference.route',
        decision: auditDecision,
        code,
        reason,
        payload_digest: payloadDigest || '0'.repeat(64),
        request_id: requestId,
        stage: 'router',
      });
      out.audit_event_id = receipt.event_id;
      out.audit_sequence = receipt.sequence;
    } catch (error) {
      out.decision = 'DENY';
      out.route = 'NONE';
      out.code = 'AUDIT_STORAGE_FAILURE';
      out.reason = `Audit storage failed, so routing is refused: ${error instanceof Error ? error.message : 'unknown error'}`;
      out.error = { code: out.code, message: out.reason };
      out.provider = null;
      out.audit_event_id = '';
      out.audit_sequence = null;
    }
    return out;
  };

  if (!agentId || !ROLES.includes(roleInput as Role)) {
    return result('DENY', 'NONE', 'IDENTITY_INVALID', `Agent id and a registered role are required; got role ${roleInput || 'none'}.`);
  }
  const role = roleInput as Role;
  const token = parseToken(request.capability_token);
  if (!token) {
    return result('DENY', 'NONE', 'CAPABILITY_MALFORMED', 'A signed capability token is required to route inference.');
  }
  const identity = deps.capabilities.verify(token, {
    audience: ROUTER_AUDIENCE,
    agent_id: agentId,
    role,
    operation: INFERENCE_OPERATION,
    session_id: request.session_id,
  });
  if (!identity.ok) {
    const denied = identity as { ok: false; code: string; message: string };
    return result('DENY', 'NONE', denied.code, denied.message);
  }

  if (request.direct_provider_access === true) {
    return result('DENY', 'NONE', 'ROUTER_BYPASS_DENIED', 'A worker may not open a provider connection directly; every inference request passes through the ISI router.');
  }

  if (payloadDigest === '') {
    return result('DENY', 'NONE', 'TASK_NOT_CANONICAL', 'The task text cannot be canonicalised for an audit digest.');
  }

  if (request.prefer === 'online' || request.provider_id) {
    const provider = request.provider_id ? providerById(request.provider_id) : ONLINE_PROVIDERS.find((entry) => providerConfigured(entry)) ?? ONLINE_PROVIDERS[0];
    if (!provider || provider.kind !== 'online') {
      return result('DENY', 'NONE', 'PROVIDER_UNKNOWN', `${String(request.provider_id ?? 'online')} is not an approved online provider.`);
    }
    if (request.provider_id && provider.port !== 443 && provider.kind === 'online') {
      return result('DENY', 'NONE', 'PROVIDER_UNKNOWN', `${provider.id} is not reachable on an approved port.`);
    }

    if (!onlinePermitted(classification, request.explicit_online_authorization === true)) {
      return result('DENY', 'NONE', 'ONLINE_CLASSIFICATION_DENIED', `Classification ${classification} may not leave the host online without explicit human authorisation for that level.`);
    }

    const redaction = redactPayload({ task: taskText, agent_id: agentId, model: provider.model });
    if (!redaction.ok) {
      return result('DENY', 'NONE', redaction.code, `Redaction failed: ${redaction.reason}`);
    }

    const egress = authorizeEgress({ host: provider.host, port: provider.port, method: 'POST', payload_bytes: redaction.bytes });
    if (!egress.allowed) {
      return result('DENY', 'NONE', egress.code, egress.reason, {
        egress,
        redaction: { applied: redaction.findings.length > 0, findings: redaction.findings.length, bytes: redaction.bytes, digest: redaction.digest },
      });
    }

    const health = deps.health.get(provider.id).status;
    if (health !== 'UP') {
      const localHealth = deps.health.get(LOCAL_PROVIDER.id).status;
      if (localPermitted(classification) && localHealth === 'UP') {
        return result('APPROVE', 'LOCAL', 'LOCAL_FALLBACK', `${provider.id} is ${health}; the task is permitted for local inference, so it falls back to ${LOCAL_PROVIDER.id}.`, {
          provider: { id: LOCAL_PROVIDER.id, kind: 'local', host: LOCAL_PROVIDER.host, port: LOCAL_PROVIDER.port, model: LOCAL_PROVIDER.model },
          fallback: 'LOCAL_FALLBACK',
          egress,
          redaction: { applied: redaction.findings.length > 0, findings: redaction.findings.length, bytes: redaction.bytes, digest: redaction.digest },
        });
      }
      return result('DENY', 'NONE', 'LOCAL_FALLBACK_DENIED', `${provider.id} is ${health} and no local runtime is available to take the task.`, {
        egress,
        redaction: { applied: redaction.findings.length > 0, findings: redaction.findings.length, bytes: redaction.bytes, digest: redaction.digest },
      });
    }

    if (!providerConfigured(provider)) {
      const localHealth = deps.health.get(LOCAL_PROVIDER.id).status;
      if (localHealth === 'UP') {
        return result('APPROVE', 'LOCAL', 'LOCAL_FALLBACK', `${provider.id} has no configured credentials; the task falls back to local inference.`, {
          provider: { id: LOCAL_PROVIDER.id, kind: 'local', host: LOCAL_PROVIDER.host, port: LOCAL_PROVIDER.port, model: LOCAL_PROVIDER.model },
          fallback: 'LOCAL_FALLBACK',
        });
      }
      return result('DENY', 'NONE', 'PROVIDER_NOT_CONFIGURED', `${provider.id} has no configured credentials and no local runtime is available.`);
    }

    return result('APPROVE', 'ONLINE', 'ONLINE_AUTHORIZED', `${provider.id} is allowlisted, classification ${classification} is authorised for online routing, redaction passed and the provider is healthy.`, {
      provider: { id: provider.id, kind: 'online', host: provider.host, port: provider.port, model: provider.model },
      egress,
      redaction: { applied: redaction.findings.length > 0, findings: redaction.findings.length, bytes: redaction.bytes, digest: redaction.digest },
    });
  }

  // Local route. Local inference is the default and never leaves the host.
  const localHealth = deps.health.get(LOCAL_PROVIDER.id).status;
  if (localHealth !== 'UP') {
    return result('DENY', 'NONE', 'LOCAL_RUNTIME_UNAVAILABLE', `Local inference is the authorised route, but ${LOCAL_PROVIDER.id} is ${localHealth}; nothing was sent.`);
  }
  return result('APPROVE', 'LOCAL', 'LOCAL_AUTHORIZED', `Classification ${classification} routes to local inference ${LOCAL_PROVIDER.id}; no egress occurs.`, {
    provider: { id: LOCAL_PROVIDER.id, kind: 'local', host: LOCAL_PROVIDER.host, port: LOCAL_PROVIDER.port, model: LOCAL_PROVIDER.model },
  });
}
