import { NextResponse } from 'next/server';
import { CONNECTOR_TOKEN, callConnector, missingToken, sameOrigin, sessionToken } from '@/lib/server/connector';

// Server-side bridge to the ISI connection engine (cmd/isi-connector).
//
// The browser talks only to this origin and authenticates with the httpOnly
// session cookie. The connector token, the master key and every provider
// credential stay on the server. Console requests are marked with
// X-ISI-Console, which makes the connector refuse the shared token as an
// identity: the application uses sessions, the token is a machine credential.
export const runtime = 'nodejs';
export const dynamic = 'force-dynamic';

type Context = { params: Promise<{ path: string[] }> };

// Only the sign-in flow may be reached without a session.
const PRE_AUTH = new Set(['auth/status', 'auth/login', 'auth/bootstrap', 'auth/logout']);

async function forward(request: Request, context: Context, method: string) {
  if (!CONNECTOR_TOKEN) return missingToken();

  const { path } = await context.params;
  const route = path.join('/');

  if (method !== 'GET' && !sameOrigin(request)) {
    return NextResponse.json({ error: 'cross-origin request refused' }, { status: 403 });
  }

  const session = sessionToken(request);
  if (!PRE_AUTH.has(route) && !session) {
    return NextResponse.json(
      { error: 'sign in to Omnibot Buddy to continue', code: 'session_required' },
      { status: 401 },
    );
  }

  const headers: Record<string, string> = { Accept: 'application/json' };
  let body: string | undefined;
  if (method !== 'GET' && method !== 'DELETE') {
    body = await request.text();
    headers['Content-Type'] = 'application/json';
  }

  try {
    const upstream = await callConnector(
      route,
      { method, headers, body: body && body.trim() !== '' ? body : (method === 'POST' || method === 'PUT' || method === 'PATCH' ? '{}' : undefined) },
      { session },
    );

    // Streaming responses are piped through untouched.
    if (route === 'stream') {
      return new NextResponse(upstream.body, {
        status: upstream.status,
        headers: {
          'Content-Type': upstream.headers.get('content-type') ?? 'text/event-stream',
          'Cache-Control': 'no-store',
        },
      });
    }

    const payload = await upstream.text();
    return new NextResponse(payload, {
      status: upstream.status,
      headers: {
        'Content-Type': upstream.headers.get('content-type') ?? 'application/json',
        'Cache-Control': 'no-store',
      },
    });
  } catch (error) {
    const target = process.env.ISI_CONNECTOR_URL ?? 'http://127.0.0.1:8610';
    return NextResponse.json(
      {
        error: `ISI connector unreachable at ${target}: ${(error as Error).message}. Start it with: go run ./cmd/isi-connector`,
        code: 'connector_unreachable',
      },
      { status: 502 },
    );
  }
}

export async function GET(request: Request, context: Context) {
  return forward(request, context, 'GET');
}

export async function POST(request: Request, context: Context) {
  return forward(request, context, 'POST');
}

export async function PATCH(request: Request, context: Context) {
  return forward(request, context, 'PATCH');
}

export async function PUT(request: Request, context: Context) {
  return forward(request, context, 'PUT');
}

export async function DELETE(request: Request, context: Context) {
  return forward(request, context, 'DELETE');
}
