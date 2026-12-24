import { NextResponse } from 'next/server';
import { controlPlane } from '@/lib/cos/control-plane';

export const dynamic = 'force-dynamic';

const NO_STORE = { 'Cache-Control': 'no-store' };

export async function GET() {
  try {
    const plane = controlPlane();
    const verification = plane.audit.verify();
    return NextResponse.json(
      {
        verification,
        public_key_pem: plane.audit.publicPem(),
        public_key_kid: plane.audit.kid(),
        checkpoints: plane.audit.checkpoints(),
        recent: plane.audit.tail(10),
      },
      { headers: NO_STORE },
    );
  } catch (error) {
    return NextResponse.json(
      { error: 'AUDIT_UNAVAILABLE', message: error instanceof Error ? error.message : 'The audit log could not be read.' },
      { status: 500, headers: NO_STORE },
    );
  }
}

export async function POST(request: Request) {
  let body: { operation?: string };
  try {
    body = await request.json();
  } catch {
    return NextResponse.json({ error: 'Body must be JSON.' }, { status: 400, headers: NO_STORE });
  }
  if (body.operation !== 'checkpoint') {
    return NextResponse.json({ error: 'Use {"operation":"checkpoint"} to sign the current chain head.' }, { status: 400, headers: NO_STORE });
  }
  try {
    const plane = controlPlane();
    const checkpoint = plane.audit.checkpoint();
    return NextResponse.json({ checkpoint, verification: plane.audit.verify() }, { headers: NO_STORE });
  } catch (error) {
    return NextResponse.json(
      { error: 'CHECKPOINT_FAILED', message: error instanceof Error ? error.message : 'The checkpoint could not be written.' },
      { status: 500, headers: NO_STORE },
    );
  }
}
