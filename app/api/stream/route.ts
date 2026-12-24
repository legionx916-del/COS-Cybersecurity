import { NextResponse } from 'next/server';

// The original implementation opened a Unix domain socket to a local COS runtime
// (net.createConnection('/tmp/cos_runtime.sock')). That is Node-only and cannot run
// on an edge deployment, so this route now reports the bridge as unavailable instead
// of pretending a quantum link exists.
export async function POST(request: Request) {
  let promptLength = 0;
  try {
    const body = await request.json();
    if (typeof body?.raw_prompt === 'string') promptLength = body.raw_prompt.length;
  } catch {
    // Malformed JSON is treated as an empty prompt.
  }

  return NextResponse.json(
    {
      status: 'QUANTUM_LINK_DISCONNECTED',
      payload: 'COS_RUNTIME_BRIDGE_UNAVAILABLE',
      telemetry: 'QUBITS: OFFLINE',
      quantum_token: '',
      message:
        'No local COS runtime socket is configured for this deployment. Run the console on a host with the runtime bridge listening, or treat this endpoint as offline.',
      received_prompt_length: promptLength,
    },
    { status: 503 },
  );
}
