import { NextResponse } from 'next/server';
import { runSecurityMatrix } from '@/lib/cos/security-matrix';

export const dynamic = 'force-dynamic';

const NO_STORE = { 'Cache-Control': 'no-store' };

export async function GET() {
  return NextResponse.json(
    {
      matrix: 'T001-T025 plus R01',
      description:
        'POST to run the adversarial matrix against a fresh control plane in a temporary state directory with real keys, a real SQLite store and a real audit chain. Nothing from the live chain is modified.',
    },
    { headers: NO_STORE },
  );
}

export async function POST() {
  try {
    const report = runSecurityMatrix();
    return NextResponse.json(report, { headers: NO_STORE });
  } catch (error) {
    return NextResponse.json(
      { ok: false, error: 'MATRIX_FAILED', message: error instanceof Error ? error.message : 'The security matrix could not run.' },
      { status: 500, headers: NO_STORE },
    );
  }
}
