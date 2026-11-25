import { NextResponse } from 'next/server';
import { CONNECTOR_TOKEN, callConnector, cookieOptions, missingToken, sameOrigin } from '@/lib/server/connector';
import { SESSION_COOKIE } from '@/lib/session';

export const runtime = 'nodejs';
export const dynamic = 'force-dynamic';

export async function POST(request: Request) {
  if (!CONNECTOR_TOKEN) return missingToken();
  if (!sameOrigin(request)) {
    return NextResponse.json({ error: 'cross-origin request refused' }, { status: 403 });
  }
  const body = await request.text();
  let upstream: Response;
  try {
    upstream = await callConnector('auth/login', { method: 'POST', body }, { console: false });
  } catch (error) {
    return NextResponse.json(
      { error: `ISI connector unreachable: ${(error as Error).message}` },
      { status: 502 },
    );
  }
  const payload = await upstream.json().catch(() => ({}));
  if (!upstream.ok) {
    return NextResponse.json({ error: payload?.error ?? `sign-in failed with HTTP ${upstream.status}` }, { status: upstream.status });
  }

  const response = NextResponse.json({
    user: payload.user,
    role_for: payload.role_for,
    session: payload.session,
  });
  // The token is stored in an httpOnly cookie and never returned to JavaScript.
  response.cookies.set(SESSION_COOKIE, payload.token, cookieOptions(12 * 60 * 60));
  return response;
}
