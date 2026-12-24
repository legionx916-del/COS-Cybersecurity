import { NextResponse } from 'next/server';
import { localChatTarget, localFingerprint, probeRuntimes } from '@/lib/local-models';
import { modelProviderAsync } from '@/lib/isi-llm';

export const dynamic = 'force-dynamic';

/**
 * What this device can actually run, right now.
 *
 * Every probe is loopback-only and key-free. An offline device returns quickly with everything
 * marked offline; ISI then answers from its deterministic brain.
 */
export async function GET() {
  const runtimes = await probeRuntimes();
  const chat = await localChatTarget();

  return NextResponse.json(
    {
      runtimes,
      chat,
      fingerprint: localFingerprint(runtimes),
      provider: await modelProviderAsync(),
      online: runtimes.filter((runtime) => runtime.online).length,
      total: runtimes.length,
    },
    { headers: { 'Cache-Control': 'no-store' } },
  );
}
