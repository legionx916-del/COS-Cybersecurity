import type { Metadata } from 'next';
import { Suspense } from 'react';
import Assistant from '@/components/Assistant';

export const metadata: Metadata = {
  title: 'Assistant — Omnibot Buddy',
  description: 'The Omnibot Buddy assistant: reasoning over the records saved in your workspace.',
};

export const dynamic = 'force-dynamic';

export default function AssistantPage() {
  return (
    <Suspense fallback={<div className="min-h-dvh bg-black" />}>
      <Assistant />
    </Suspense>
  );
}
