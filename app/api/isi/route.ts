import { NextResponse } from 'next/server';
import { respond } from '@/lib/isi-brain';
import { askModel, modelProviderAsync } from '@/lib/isi-llm';
import { authorize, snapshot } from '@/lib/cos/engine';

export const dynamic = 'force-dynamic';

export async function POST(request: Request) {
  try {
    const body = await request.json();
    const message = typeof body?.message === 'string' ? body.message : '';
    const leadId = typeof body?.leadId === 'string' ? body.leadId : undefined;

    if (!message.trim()) {
      return NextResponse.json(
        {
          reply: 'Say something and I will answer.',
          chips: ['Tell me about the job', 'Show me the packages', 'Open the territory map'],
        },
        { status: 400 },
      );
    }

    // The deterministic brain always runs: it owns the quick replies, links and authorization intent,
    // and it is the fallback whenever the model is unavailable.
    const base = respond(message, leadId);
    const generated = await askModel(message, leadId);
    const reply = generated ? { ...base, reply: generated } : base;

    // Anything ISI issues to the outside world goes through the COS Φ chain first.
    let receipt: { id: string; epoch: number; hash: string; prev: string } | undefined;
    if (reply.authorize) {
      const state = snapshot();
      const decision = authorize({
        action: reply.authorize.action,
        subject: reply.authorize.subject,
        domain: 'Cybersecurity',
        epoch: state.epoch,
        state_hash: state.state_hash,
        attested: true,
        signers: state.nodes.slice(0, state.threshold),
      });

      if (decision.ok) {
        receipt = {
          id: decision.receipt.receipt_id,
          epoch: decision.receipt.epoch,
          hash: decision.receipt.decision_hash,
          prev: decision.receipt.prev_hash,
        };
      }
    }

    return NextResponse.json(
      { ...reply, receipt, provider: await modelProviderAsync() },
      { headers: { 'Cache-Control': 'no-store' } },
    );
  } catch {
    return NextResponse.json(
      {
        reply: 'That message did not parse. Send plain text and I will pick it up.',
        chips: ['Tell me about the job', 'Show me the packages'],
      },
      { status: 400 },
    );
  }
}
