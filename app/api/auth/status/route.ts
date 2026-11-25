import { NextResponse } from 'next/server';
import { CONNECTOR_TOKEN, callConnector, missingToken } from '@/lib/server/connector';

export const runtime = 'nodejs';
export const dynamic = 'force-dynamic';

// Public (to this origin) sign-in readiness: whether first-owner creation is
// still possible and whether the shared token has been retired.
export async function GET() {
  if (!CONNECTOR_TOKEN) return missingToken();
  try {
    const upstream = await callConnector('auth/status', { method: 'GET' }, { console: false });
    const payload = await upstream.json().catch(() => ({}));
    return NextResponse.json(payload, { status: upstream.status });
  } catch (error) {
    return NextResponse.json(
      { error: `ISI connector unreachable: ${(error as Error).message}`, identity_available: false, bootstrap_available: false },
      { status: 502 },
    );
  }
}
