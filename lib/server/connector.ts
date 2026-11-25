import { SESSION_COOKIE } from '@/lib/session';

// Server-only helpers for talking to the ISI connector. The connector token is a
// transport credential held by the console server; it is never sent to a browser.
export const CONNECTOR_URL = (process.env.ISI_CONNECTOR_URL ?? 'http://127.0.0.1:8610').replace(/\/+$/, '');
export const CONNECTOR_TOKEN = process.env.ISI_CONNECTOR_TOKEN ?? '';

export function readCookie(request: Request, name: string): string {
  const header = request.headers.get('cookie') ?? '';
  for (const part of header.split(';')) {
    const [key, ...rest] = part.trim().split('=');
    if (key === name) return decodeURIComponent(rest.join('='));
  }
  return '';
}

export function sessionToken(request: Request): string {
  return readCookie(request, SESSION_COOKIE);
}

export async function callConnector(
  path: string,
  init: RequestInit = {},
  options: { session?: string; console?: boolean } = {},
): Promise<Response> {
  const headers: Record<string, string> = {
    'X-ISI-Token': CONNECTOR_TOKEN,
    Accept: 'application/json',
    ...((init.headers as Record<string, string> | undefined) ?? {}),
  };
  if (options.console !== false) headers['X-ISI-Console'] = '1';
  if (options.session) headers['X-ISI-Session'] = options.session;
  if (init.body && !headers['Content-Type']) headers['Content-Type'] = 'application/json';
  return fetch(`${CONNECTOR_URL}/v1/${path.replace(/^\/+/, '')}`, {
    ...init,
    headers,
    cache: 'no-store',
  });
}

// Mutating browser requests must come from this origin. SameSite cookies already
// block cross-site POSTs in modern browsers; this is the explicit second check.
export function sameOrigin(request: Request): boolean {
  const origin = request.headers.get('origin');
  if (!origin) return true;
  try {
    const originHost = new URL(origin).host;
    const requestHost = request.headers.get('host') ?? new URL(request.url).host;
    return originHost === requestHost;
  } catch {
    return false;
  }
}

export function cookieOptions(maxAgeSeconds: number) {
  return {
    httpOnly: true,
    sameSite: 'lax' as const,
    secure: process.env.NODE_ENV === 'production',
    path: '/',
    maxAge: maxAgeSeconds,
  };
}

export function missingToken(reason = 'ISI_CONNECTOR_TOKEN is not configured on the console server. Add it to .env, start cmd/isi-connector with the same value, and restart the console.') {
  return Response.json({ error: reason, code: 'connector_unconfigured' }, { status: 503 });
}
