import type { Metadata } from 'next';
import { Suspense } from 'react';
import SecurityPanel from '@/components/SecurityPanel';

export const metadata: Metadata = {
  title: 'Security — Omnibot Buddy',
  description: 'Sessions, identity audit and workspace key rotation.',
};

export const dynamic = 'force-dynamic';

export default function SecurityPage() {
  return (
    <Suspense fallback={<div className="min-h-dvh bg-black" />}>
      <SecurityPanel />
    </Suspense>
  );
}
