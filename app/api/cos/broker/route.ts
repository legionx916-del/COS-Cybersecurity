import { NextResponse } from 'next/server';
import { digestJson } from '@/lib/cos/canonical';
import { BROKER_AUDIENCE, executeTool, type ToolRequest } from '@/lib/cos/broker';
import { controlPlane } from '@/lib/cos/control-plane';
import { POLICY_VERSION, ROLES, approvalQuorumFor, type Role } from '@/lib/cos/policy';
import type { SignedApproval } from '@/lib/cos/approvals';
import type { SignedCapability } from '@/lib/cos/capabilities';

export const dynamic = 'force-dynamic';

const NO_STORE = { 'Cache-Control': 'no-store' };

/**
 * The HTTP surface of `cosExecuteTool`.
 *
 * When the console calls this route it acts as the local human operator: if no capability token
 * is supplied, one short-lived token is issued for the selected agent and role; if the tool is
 * high impact and no approval tokens are supplied, the local operators sign approvals bound to
 * the exact payload digest. External callers can supply their own signed tokens instead by
 * setting `issue_capability: false`, `capability_token` and `approval_tokens`.
 */
export async function POST(request: Request) {
  let body: {
    tool_name?: string;
    role?: string;
    agent_id?: string;
    framework?: string;
    arguments?: Record<string, unknown>;
    request_id?: string;
    capability_token?: SignedCapability | string;
    approval_tokens?: SignedApproval[];
    issue_capability?: boolean;
    sign_approvals?: boolean;
    operators?: string[];
  };

  try {
    body = await request.json();
  } catch {
    return NextResponse.json({ error: 'Body must be JSON.' }, { status: 400, headers: NO_STORE });
  }

  if (!body.tool_name || typeof body.tool_name !== 'string') {
    return NextResponse.json({ error: 'tool_name is required.' }, { status: 400, headers: NO_STORE });
  }
  if (!body.role || !ROLES.includes(body.role as Role)) {
    return NextResponse.json({ error: `role must be one of ${ROLES.join(', ')}.` }, { status: 400, headers: NO_STORE });
  }
  if (body.arguments !== undefined && (typeof body.arguments !== 'object' || body.arguments === null || Array.isArray(body.arguments))) {
    return NextResponse.json({ error: 'arguments must be a JSON object.' }, { status: 400, headers: NO_STORE });
  }

  try {
    const plane = controlPlane();
    plane.approvals.ensureDefaultOperators();
    const role = body.role as Role;
    const agentId = (body.agent_id || `console-${role}-01`).trim();
    const args = body.arguments ?? {};
    const requestId = body.request_id || `req_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 8)}`;

    let capabilityToken: SignedCapability | string | undefined = body.capability_token;
    let capabilityIssued = false;
    if (!capabilityToken && body.issue_capability !== false) {
      capabilityToken = plane.issueCapability({
        agent_id: agentId,
        role,
        audience: BROKER_AUDIENCE,
        framework: body.framework || 'console',
        ttl_seconds: 120,
      });
      capabilityIssued = true;
    }
    if (!capabilityToken) {
      return NextResponse.json({ error: 'capability_token is required when issue_capability is false.' }, { status: 400, headers: NO_STORE });
    }

    let approvalTokens = Array.isArray(body.approval_tokens) ? body.approval_tokens : [];
    let approvalDigest: string | null = null;
    if (approvalTokens.length === 0 && body.sign_approvals === true) {
      const quorum = approvalQuorumFor(body.tool_name);
      if (quorum > 0) {
        approvalDigest = digestJson({ tool_name: body.tool_name, arguments: args, schema_version: '1.0', policy_version: POLICY_VERSION });
        const operators = (body.operators ?? ['michael.lopez', 'quorum.operator']).slice(0, quorum);
        approvalTokens = operators.map((operator) =>
          plane.issueApproval(operator, { tool_name: body.tool_name as string, payload_digest: approvalDigest as string, quorum }),
        );
      }
    }

    const toolRequest: ToolRequest = {
      request_id: requestId,
      agent_id: agentId,
      role,
      tool_name: body.tool_name,
      schema_version: '1.0',
      arguments: args,
      capability_token: capabilityToken,
      approval_tokens: approvalTokens,
    };
    const result = executeTool(plane, toolRequest);

    return NextResponse.json(
      {
        result,
        capability_issued: capabilityIssued,
        approval_digest: approvalDigest,
        approvals_signed: approvalTokens.length,
        policy_version: POLICY_VERSION,
      },
      { headers: NO_STORE },
    );
  } catch (error) {
    return NextResponse.json(
      { error: 'BROKER_REQUEST_FAILED', message: error instanceof Error ? error.message : 'The broker could not process the request.' },
      { status: 500, headers: NO_STORE },
    );
  }
}
