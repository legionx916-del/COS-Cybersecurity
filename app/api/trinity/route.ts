import { NextResponse } from 'next/server';
import { runTrinity } from '@/lib/trinity/orchestrator';
import { askModel, modelProviderAsync } from '@/lib/isi-llm';

export const dynamic = 'force-dynamic';

export async function POST(request: Request) {
  try {
    const body = await request.json();
    const message = typeof body?.message === 'string' ? body.message : '';
    const leadId = typeof body?.leadId === 'string' ? body.leadId : undefined;

    if (!message.trim()) {
      return NextResponse.json(
        {
          reply: 'Give me a request and Trinity will route it.',
          chips: ['Tell me about the job', 'Show me the packages', 'Open the territory map'],
        },
        { status: 400 },
      );
    }

    const run = runTrinity(message, leadId);
    const authorized = run.outcomes.filter((o) => o.ok);
    const first = authorized[0];

    // The engines and the kernel are deterministic; the model, when one is running locally, speaks
    // after them rather than for them. With no model reachable this line simply does not appear.
    const generated = await askModel(message, leadId);
    const reply = generated ? `${run.reply}\n\n${generated}` : run.reply;

    return NextResponse.json(
      {
        reply,
        chips: run.chips,
        link: run.link,
        run: {
          id: run.id,
          pattern: run.pattern,
          reason: run.reason,
          agents: run.agents.map((a) => ({ agent: a.agent, role: a.role, proposals: a.proposals.length })),
          debate: run.debate
            ? {
                topic: run.debate.topic,
                rounds: run.debate.rounds.length,
                resolver: run.debate.resolver,
                resolution: run.debate.resolution,
              }
            : undefined,
          swarm: run.swarm
            ? {
                agreement: run.swarm.agreement,
                clusters: run.swarm.clusters.length,
                consensus: run.swarm.consensus.slice(0, 240),
              }
            : undefined,
          outcomes: run.outcomes,
        },
        receipt: first?.receipt,
        provider: await modelProviderAsync(),
      },
      { headers: { 'Cache-Control': 'no-store' } },
    );
  } catch {
    return NextResponse.json(
      {
        reply: 'That request did not parse. Send plain text and Trinity will pick it up.',
        chips: ['Tell me about the job', 'Show me the packages'],
      },
      { status: 400 },
    );
  }
}
