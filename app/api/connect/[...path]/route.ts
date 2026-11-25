import { NextResponse } from 'next/server';

// Server-side bridge to the ISI connection engine (cmd/isi-connector).
//
// The browser talks only to this origin. The connector token, the master key and
// every provider credential stay on the server: no key is ever placed in a
// client bundle or returned in a response.
export const runtime = 'nodejs';
export const dynamic = 'force-dynamic';

const CONNECTOR_URL = (process.env.ISI_CONNECTOR_URL ?? 'http://127.0.0.1:8610').replace(/\/+$/, '');
const CONNECTOR_TOKEN = process.env.ISI_CONNECTOR_TOKEN ?? '';

type Context = { params: Promise<{ path: string[] }> };

async function forward(request: Request, context: Context, method: string) {
  if (!CONNECTOR_TOKEN) {
    return NextResponse.json(
      {
        error:
          'ISI_CONNECTOR_TOKEN is not configured on the console server. Add it to .env, start cmd/isi-connector with the same value, and restart the console.',
      },
      { status: 503 },
    );
  }

  const { path } = await context.params;
  const target = `${CONNECTOR_URL}/v1/${path.map(encodeURIComponent).join('/')}`;

  const headers: Record<string, string> = {
    'X-ISI-Token': CONNECTOR_TOKEN,
    Accept: 'application/json',
  };

  const init: RequestInit = { method, headers, cache: 'no-store' };

  if (method !== 'GET' && method !== 'DELETE') {
    const body = await request.text();
    headers['Content-Type'] = 'application/json';
    init.body = body && body.trim() !== '' ? body : '{}';
  }

  try {
    const upstream = await fetch(target, init);

    // Streaming responses are piped through untouched.
    if (path.length === 1 && path[0] === 'stream') {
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
    return NextResponse.json(
      {
        error: `ISI connector unreachable at ${CONNECTOR_URL}: ${(error as Error).message}. Start it with: go run ./cmd/isi-connector`,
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
