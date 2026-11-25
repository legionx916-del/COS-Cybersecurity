import type { Metadata } from 'next';
import { Suspense } from 'react';
import IntegrationsPanel from '@/components/Integrations';

export const metadata: Metadata = {
  title: 'Integrations — Omnibot Buddy',
  description: 'Scoped, approved external actions with execution receipts.',
};

export const dynamic = 'force-dynamic';

export default function IntegrationsPage() {
  return (
    <Suspense fallback={<div className="min-h-dvh bg-black" />}>
      <IntegrationsPanel />
    </Suspense>
  );
}
