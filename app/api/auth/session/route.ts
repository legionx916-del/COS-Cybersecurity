import { NextResponse } from 'next/server';
import { CONNECTOR_TOKEN, callConnector, missingToken, sessionToken } from '@/lib/server/connector';
import { SESSION_COOKIE } from '@/lib/session';

export const runtime = 'nodejs';
export const dynamic = 'force-dynamic';

export async function GET(request: Request) {
  if (!CONNECTOR_TOKEN) return missingToken();
  const session = sessionToken(request);
  if (!session) {
    return NextResponse.json({ error: 'not signed in', code: 'session_required' }, { status: 401 });
  }
  let upstream: Response;
  try {
    upstream = await callConnector('auth/me', { method: 'GET' }, { session });
  } catch (error) {
    return NextResponse.json({ error: `ISI connector unreachable: ${(error as Error).message}` }, { status: 502 });
  }
  const payload = await upstream.json().catch(() => ({}));
  if (!upstream.ok) {
    const response = NextResponse.json(
      { error: payload?.error ?? 'session is no longer valid', code: 'session_required' },
      { status: 401 },
    );
    response.cookies.set(SESSION_COOKIE, '', { httpOnly: true, path: '/', maxAge: 0 });
    return response;
  }
  return NextResponse.json(payload);
}
