import { NextResponse } from 'next/server';
import { CONNECTOR_TOKEN, callConnector, cookieOptions, missingToken, sameOrigin, sessionToken } from '@/lib/server/connector';
import { SESSION_COOKIE } from '@/lib/session';

export const runtime = 'nodejs';
export const dynamic = 'force-dynamic';

export async function POST(request: Request) {
  if (!CONNECTOR_TOKEN) return missingToken();
  if (!sameOrigin(request)) {
    return NextResponse.json({ error: 'cross-origin request refused' }, { status: 403 });
  }
  const session = sessionToken(request);
  let revoked = false;
  if (session) {
    try {
      const upstream = await callConnector('auth/logout', { method: 'POST', body: '{}' }, { session });
      revoked = upstream.ok;
    } catch {
      // The cookie is cleared regardless; the session still expires on its own.
      revoked = false;
    }
  }
  const response = NextResponse.json({ signed_out: true, revoked });
  response.cookies.set(SESSION_COOKIE, '', cookieOptions(0));
  return response;
}
