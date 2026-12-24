import { NextResponse } from 'next/server';
import { INFERENCE_OPERATION } from '@/lib/cos/capabilities';
import type { Classification } from '@/lib/cos/classification';
import { controlPlane } from '@/lib/cos/control-plane';
import { ROUTER_AUDIENCE, routerStatus } from '@/lib/cos/inference-router';
import { ROLES, type Role } from '@/lib/cos/policy';
import { probeRuntimes } from '@/lib/local-models';
import { choosePattern } from '@/lib/trinity/orchestrator';
import { FRAMEWORK_IDENTITY, runGovernedTrinity } from '@/lib/trinity/governed';
import type { Pattern } from '@/lib/trinity/types';

export const dynamic = 'force-dynamic';

const NO_STORE = { 'Cache-Control': 'no-store' };

async function refreshLocalHealth(): Promise<void> {
  const plane = controlPlane();
  try {
    const runtimes = await probeRuntimes();
    const ollama = runtimes.find((runtime) => runtime.id === 'ollama');
    if (ollama?.online) plane.health.set('ollama_primary', 'UP', `Ollama answered on 127.0.0.1:11434 with ${ollama.models.length} model(s).`);
    else plane.health.set('ollama_primary', 'DOWN', 'No local Ollama runtime answered on loopback.');
  } catch {
    plane.health.set('ollama_primary', 'DOWN', 'The local runtime probe failed.');
  }
}

export async function GET() {
  try {
    await refreshLocalHealth();
    const plane = controlPlane();
    return NextResponse.json(
      {
        router: routerStatus(plane.health),
        frameworks: FRAMEWORK_IDENTITY,
        audit: plane.audit.verify(),
      },
      { headers: NO_STORE },
    );
  } catch (error) {
    return NextResponse.json(
      { error: 'ROUTER_UNAVAILABLE', message: error instanceof Error ? error.message : 'The router gate could not be read.' },
      { status: 500, headers: NO_STORE },
    );
  }
}

export async function POST(request: Request) {
  let body: {
    mode?: string;
    message?: string;
    leadId?: string;
    pattern?: string;
    agent_id?: string;
    role?: string;
    framework?: string;
    task_text?: string;
    prefer?: 'local' | 'online' | 'auto';
    provider_id?: string;
    claimed_classification?: Classification;
    explicit_online_authorization?: boolean;
    direct_provider_access?: boolean;
    capability_token?: string;
  };
  try {
    body = await request.json();
  } catch {
    return NextResponse.json({ error: 'Body must be JSON.' }, { status: 400, headers: NO_STORE });
  }

  try {
    await refreshLocalHealth();
    const plane = controlPlane();

    if (body.mode === 'run') {
      const message = typeof body.message === 'string' ? body.message.trim() : '';
      if (!message) return NextResponse.json({ error: 'message is required for a governed run.' }, { status: 400, headers: NO_STORE });
      const pattern = (['crew', 'debate', 'swarm'].includes(String(body.pattern)) ? body.pattern : choosePattern(message).pattern) as Pattern;
      const governed = runGovernedTrinity(plane, pattern, message, typeof body.leadId === 'string' ? body.leadId : undefined);
      const authorized = governed.run ? governed.run.outcomes.filter((outcome) => outcome.ok).length : 0;
      return NextResponse.json(
        {
          framework: governed.framework,
          agent_id: governed.agent_id,
          role: governed.role,
          refused: governed.refused,
          routing: governed.routing,
          run: governed.run
            ? {
                id: governed.run.id,
                pattern: governed.run.pattern,
                reply: governed.run.reply,
                outcomes: governed.run.outcomes,
                authorized_proposals: authorized,
              }
            : null,
        },
        { headers: NO_STORE },
      );
    }

    const roleInput = String(body.role ?? '');
    if (!ROLES.includes(roleInput as Role)) {
      return NextResponse.json({ error: `role must be one of ${ROLES.join(', ')}.` }, { status: 400, headers: NO_STORE });
    }
    const role = roleInput as Role;
    const agentId = (body.agent_id || `console-${role}-01`).trim();
    const taskText = typeof body.task_text === 'string' ? body.task_text : '';
    if (!taskText.trim()) {
      return NextResponse.json({ error: 'task_text is required.' }, { status: 400, headers: NO_STORE });
    }
    const capabilityToken =
      body.capability_token ||
      plane.issueCapability({
        agent_id: agentId,
        role,
        audience: ROUTER_AUDIENCE,
        framework: body.framework || 'console',
        operations: [INFERENCE_OPERATION],
        ttl_seconds: 120,
      });

    const routing = plane.authorizeRoute({
      agent_id: agentId,
      role,
      framework: body.framework || 'console',
      capability_token: capabilityToken,
      task_text: taskText,
      claimed_classification: body.claimed_classification,
      prefer: body.prefer ?? 'auto',
      provider_id: body.provider_id,
      explicit_online_authorization: body.explicit_online_authorization === true,
      direct_provider_access: body.direct_provider_access === true,
    });
    return NextResponse.json({ routing }, { headers: NO_STORE });
  } catch (error) {
    return NextResponse.json(
      { error: 'ROUTER_REQUEST_FAILED', message: error instanceof Error ? error.message : 'The router request failed.' },
      { status: 500, headers: NO_STORE },
    );
  }
}
