import type { Metadata } from 'next';
import { Suspense } from 'react';
import PreservationPanel from '@/components/PreservationPanel';

export const metadata: Metadata = {
  title: 'Preservation — Omnibot Buddy',
  description: 'Checkpoints, encrypted store inventory and snapshot verification.',
};

export const dynamic = 'force-dynamic';

export default function PreservationPage() {
  return (
    <Suspense fallback={<div className="min-h-dvh bg-black" />}>
      <PreservationPanel />
    </Suspense>
  );
}
