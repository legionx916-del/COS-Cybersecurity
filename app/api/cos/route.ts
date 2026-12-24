import { NextResponse } from 'next/server';
import {
  advanceEpoch,
  adversarialDrill,
  approve,
  armInterlock,
  authorize,
  cutInterlock,
  demoRequest,
  engageSafeModeAs,
  forensicReplay,
  lastTokenVerification,
  recordRejection,
  releaseSafeModeAs,
  remember,
  snapshot,
  withdrawApproval,
} from '@/lib/cos/engine';
import type { Partition } from '@/lib/cos/memory';

export const dynamic = 'force-dynamic';

const NO_STORE = { 'Cache-Control': 'no-store' };

const PARTITIONS: Partition[] = ['working', 'long_term', 'protected', 'system_rules'];

export async function GET() {
  return NextResponse.json(snapshot(), { headers: NO_STORE });
}

export async function POST(request: Request) {
  let body: {
    scenario?: string;
    operation?: string;
    subject?: string;
    migration?: string;
    action?: string;
    operator?: string;
    reason?: string;
    partition?: string;
    key?: string;
    value?: string;
  };

  try {
    body = await request.json();
  } catch {
    return NextResponse.json({ error: 'Body must be JSON.' }, { status: 400 });
  }

  const operator = body.operator || 'Michael Lopez';

  switch (body.operation) {
    case 'heartbeat':
      return NextResponse.json({ result: armInterlock(), state: snapshot() }, { headers: NO_STORE });
    case 'cut_interlock':
      return NextResponse.json({ result: cutInterlock(), state: snapshot() }, { headers: NO_STORE });
    case 'advance_epoch': {
      const result = advanceEpoch(body.migration || 'policy-migration');
      return NextResponse.json({ result, state: snapshot() }, { headers: NO_STORE });
    }
    case 'replay':
      return NextResponse.json({ result: forensicReplay(), state: snapshot() }, { headers: NO_STORE });
    case 'verify_token':
      return NextResponse.json({ result: lastTokenVerification(), state: snapshot() }, { headers: NO_STORE });
    case 'safe_mode':
      return NextResponse.json(
        { result: engageSafeModeAs(operator, body.reason || 'operator engaged the interlock'), state: snapshot() },
        { headers: NO_STORE },
      );
    case 'release_safe_mode':
      return NextResponse.json({ result: releaseSafeModeAs(operator), state: snapshot() }, { headers: NO_STORE });
    case 'approve_action':
      return NextResponse.json(
        {
          result: body.action
            ? approve(body.action, operator, body.reason || 'operator approval from the console')
            : { ok: false, message: 'An action is required.' },
          state: snapshot(),
        },
        { headers: NO_STORE },
      );
    case 'withdraw_approval':
      return NextResponse.json(
        { result: body.action ? withdrawApproval(body.action) : false, state: snapshot() },
        { headers: NO_STORE },
      );
    case 'redteam':
      return NextResponse.json({ result: adversarialDrill(), state: snapshot() }, { headers: NO_STORE });
    case 'remember': {
      if (!body.partition || !PARTITIONS.includes(body.partition as Partition) || !body.key || !body.value) {
        return NextResponse.json({ error: 'partition, key and value are required.' }, { status: 400 });
      }
      return NextResponse.json(
        {
          result: remember(body.partition as Partition, body.key, body.value, operator, 'human'),
          state: snapshot(),
        },
        { headers: NO_STORE },
      );
    }
    default:
      break;
  }

  const scenario = typeof body.scenario === 'string' ? body.scenario : '';
  const req = demoRequest(scenario, body.subject || 'Northgate Medical Group');

  if (!req) {
    return NextResponse.json(
      {
        error:
          'Unknown scenario. Use authorized, unauthorized, stale_epoch, no_quorum, unattested, or an operation: heartbeat, cut_interlock, advance_epoch, replay, verify_token, safe_mode, release_safe_mode, approve_action, withdraw_approval, redteam, remember.',
      },
      { status: 400 },
    );
  }

  const decision = authorize(req);
  if (!decision.ok) recordRejection();

  return NextResponse.json({ decision, state: snapshot() }, { headers: NO_STORE });
}
