import { NextResponse } from 'next/server';
import { controlPlane } from '@/lib/cos/control-plane';
import type { RecoveryState } from '@/lib/cos/recovery';

export const dynamic = 'force-dynamic';

const NO_STORE = { 'Cache-Control': 'no-store' };

export async function GET() {
  try {
    return NextResponse.json(controlPlane().status(), { headers: NO_STORE });
  } catch (error) {
    return NextResponse.json(
      { error: 'CONTROL_PLANE_UNAVAILABLE', message: error instanceof Error ? error.message : 'The COS control plane could not be reached.' },
      { status: 500, headers: NO_STORE },
    );
  }
}

export async function POST(request: Request) {
  let body: {
    operation?: string;
    state?: string;
    reason?: string;
    human_authorized?: boolean;
    jti?: string;
    key?: string;
  };
  try {
    body = await request.json();
  } catch {
    return NextResponse.json({ error: 'Body must be JSON.' }, { status: 400, headers: NO_STORE });
  }

  try {
    const plane = controlPlane();

    switch (body.operation) {
      case 'audit_checkpoint': {
        const checkpoint = plane.audit.checkpoint();
        return NextResponse.json({ result: checkpoint, status: plane.status() }, { headers: NO_STORE });
      }
      case 'recover_after_restart': {
        const report = plane.recovery.recoverAfterRestart();
        return NextResponse.json({ result: report, status: plane.status() }, { headers: NO_STORE });
      }
      case 'move_recovery': {
        const state = String(body.state ?? '') as RecoveryState;
        const result = plane.recovery.transition(state, body.reason || 'operator changed the recovery state from the control plane', 'michael.lopez', {
          human_authorized: body.human_authorized === true,
        });
        return NextResponse.json({ result, status: plane.status() }, { headers: NO_STORE });
      }
      case 'trip_breaker': {
        if (!body.key) return NextResponse.json({ error: 'A breaker key is required.' }, { status: 400, headers: NO_STORE });
        plane.breakers.trip(body.key, body.reason || 'operator tripped the breaker from the control plane');
        return NextResponse.json({ result: { tripped: body.key }, status: plane.status() }, { headers: NO_STORE });
      }
      case 'reset_breaker': {
        if (!body.key) return NextResponse.json({ error: 'A breaker key is required.' }, { status: 400, headers: NO_STORE });
        plane.breakers.reset(body.key);
        return NextResponse.json({ result: { reset: body.key }, status: plane.status() }, { headers: NO_STORE });
      }
      case 'revoke_approval': {
        if (!body.jti) return NextResponse.json({ error: 'A jti is required.' }, { status: 400, headers: NO_STORE });
        plane.approvals.revokeApproval(body.jti);
        return NextResponse.json({ result: { revoked: body.jti }, status: plane.status() }, { headers: NO_STORE });
      }
      default:
        return NextResponse.json(
          { error: 'Unknown operation. Use audit_checkpoint, recover_after_restart, move_recovery, trip_breaker, reset_breaker or revoke_approval.' },
          { status: 400, headers: NO_STORE },
        );
    }
  } catch (error) {
    return NextResponse.json(
      { error: 'CONTROL_OPERATION_FAILED', message: error instanceof Error ? error.message : 'The operation failed.' },
      { status: 500, headers: NO_STORE },
    );
  }
}
