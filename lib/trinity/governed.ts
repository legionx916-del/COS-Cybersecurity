import { INFERENCE_OPERATION } from '@/lib/cos/capabilities';
import type { ControlPlane } from '@/lib/cos/control-plane';
import { ROUTER_AUDIENCE, type RouteResult } from '@/lib/cos/inference-router';
import type { Role } from '@/lib/cos/policy';
import { runTrinity } from './orchestrator';
import type { Pattern, RunRecord } from './types';

/**
 * Router-enforced orchestration.
 *
 * CrewAI, AutoGen and Swarm each receive an agent identity for their framework and ask the same
 * ISI router gate before a run. The gate decides local or online from the classification,
 * capability and policy; a refusal stops the run before any specialist files a proposal. The
 * existing orchestrator, crew, debate, swarm and kernel gate are unchanged inside this wrapper.
 */

export const FRAMEWORK_IDENTITY: Record<Pattern, { framework: string; agent_id: string; role: Role }> = {
  crew: { framework: 'crewai', agent_id: 'crewai-planner-01', role: 'planner' },
  debate: { framework: 'autogen', agent_id: 'autogen-analyst-01', role: 'analyst' },
  swarm: { framework: 'swarm', agent_id: 'swarm-researcher-01', role: 'researcher' },
};

export function routeFrameworkTask(plane: ControlPlane, pattern: Pattern, message: string): RouteResult {
  const identity = FRAMEWORK_IDENTITY[pattern];
  const token = plane.issueCapability({
    agent_id: identity.agent_id,
    role: identity.role,
    audience: ROUTER_AUDIENCE,
    framework: identity.framework,
    operations: [INFERENCE_OPERATION],
    ttl_seconds: 120,
  });
  return plane.authorizeRoute({
    agent_id: identity.agent_id,
    role: identity.role,
    framework: identity.framework,
    capability_token: token,
    task_text: message,
    prefer: 'auto',
  });
}

export interface GovernedRun {
  framework: string;
  agent_id: string;
  role: Role;
  routing: RouteResult;
  refused: boolean;
  run: RunRecord | null;
}

export function runGovernedTrinity(plane: ControlPlane, pattern: Pattern, message: string, leadId?: string): GovernedRun {
  const identity = FRAMEWORK_IDENTITY[pattern];
  const routing = routeFrameworkTask(plane, pattern, message);
  if (routing.decision !== 'APPROVE') {
    return {
      framework: identity.framework,
      agent_id: identity.agent_id,
      role: identity.role,
      routing,
      refused: true,
      run: null,
    };
  }
  const run = runTrinity(message, leadId);
  return {
    framework: identity.framework,
    agent_id: identity.agent_id,
    role: identity.role,
    routing,
    refused: false,
    run,
  };
}
