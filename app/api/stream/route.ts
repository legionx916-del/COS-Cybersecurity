import { NextResponse } from 'next/server';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import path from 'node:path';

export const runtime = 'nodejs';
export const dynamic = 'force-dynamic';

const execFileAsync = promisify(execFile);

// The cos-qvm CLI is the documented integration point (quantum/README.md):
// COS does not link the Rust workspace, it shells out and reads versioned
// JSON off stdout. Override when the built binary lives elsewhere.
const QVM_BINARY =
  process.env.COS_QVM_BINARY ?? path.join('quantum', 'target', 'release', 'cos-qvm');

const MAX_PROMPT_CHARS = 2000;
const SHOTS = 1024;
const CIRCUIT_QUBITS = 2;

type TelemetryEnvelope = {
  cos_version: string;
  module: string;
  timestamp: string;
  device: { architecture: string };
  result: { counts: Record<string, number> };
};

/** FNV-1a 32-bit, so re-running the same prompt reproduces the same run. */
function seedFromPrompt(prompt: string): number {
  let hash = 0x811c9dc5;

  for (let i = 0; i < prompt.length; i += 1) {
    hash ^= prompt.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193);
  }

  return hash >>> 0;
}

function qvmErrorDetail(error: unknown): string {
  const err = error as NodeJS.ErrnoException & { stderr?: string; stdout?: string };

  if (err?.code === 'ENOENT') {
    return `cos-qvm binary not found at ${QVM_BINARY}. Build it with: cd quantum && cargo build --release`;
  }

  return (err?.stderr || err?.stdout || err?.message || 'unknown cos-qvm failure')
    .toString()
    .trim()
    .slice(0, 800);
}

/** Probes the engine without running a circuit. */
export async function GET() {
  try {
    const { stdout } = await execFileAsync(QVM_BINARY, ['--version'], {
      timeout: 10_000,
      windowsHide: true,
    });

    const version = /COS-QVM\s+(\S+)/.exec(stdout)?.[1] ?? null;
    const policy = /Policy:\s*(\S+)/.exec(stdout)?.[1] ?? null;

    return NextResponse.json({
      status: 'QVM_READY',
      binary: QVM_BINARY,
      version,
      policy,
      capability: 'exact statevector simulation (no quantum hardware attached)',
    });
  } catch (error) {
    return NextResponse.json(
      {
        status: 'QVM_UNAVAILABLE',
        binary: QVM_BINARY,
        detail: qvmErrorDetail(error),
        capability: 'unavailable',
      },
      { status: 503 },
    );
  }
}

export async function POST(request: Request) {
  let rawPrompt = '';

  try {
    const body = await request.json();
    rawPrompt = typeof body?.raw_prompt === 'string' ? body.raw_prompt : '';
  } catch {
    return NextResponse.json(
      { status: 'BAD_REQUEST', detail: 'Request body must be JSON with a raw_prompt string.' },
      { status: 400 },
    );
  }

  if (rawPrompt.length > MAX_PROMPT_CHARS) {
    return NextResponse.json(
      { status: 'BAD_REQUEST', detail: `raw_prompt exceeds ${MAX_PROMPT_CHARS} characters.` },
      { status: 400 },
    );
  }

  const seed = seedFromPrompt(rawPrompt);

  try {
    const { stdout } = await execFileAsync(
      QVM_BINARY,
      [
        'quantum',
        'bell',
        '--qubits',
        String(CIRCUIT_QUBITS),
        '--shots',
        String(SHOTS),
        '--seed',
        String(seed),
      ],
      { timeout: 20_000, windowsHide: true, maxBuffer: 4 * 1024 * 1024 },
    );

    const envelope = JSON.parse(stdout) as TelemetryEnvelope;
    const counts = envelope?.result?.counts;

    if (!counts || Object.keys(counts).length === 0) {
      return NextResponse.json(
        {
          status: 'QVM_CONTRACT_ERROR',
          detail: 'cos-qvm returned an envelope without result.counts',
        },
        { status: 502 },
      );
    }

    const observedShots = Object.values(counts).reduce((sum, n) => sum + n, 0);

    return NextResponse.json({
      status: 'QVM_SIMULATION_OK',
      engine: 'cos-qvm',
      cos_version: envelope.cos_version,
      module: envelope.module,
      device: envelope.device,
      circuit: `bell(${CIRCUIT_QUBITS})`,
      counts,
      shots: observedShots,
      seed,
      capability: 'exact statevector simulation (no quantum hardware attached)',
    });
  } catch (error) {
    return NextResponse.json(
      {
        status: 'QVM_UNAVAILABLE',
        binary: QVM_BINARY,
        detail: qvmErrorDetail(error),
        capability: 'unavailable',
      },
      { status: 503 },
    );
  }
}
