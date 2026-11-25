import type { Metadata } from 'next';
import { Suspense } from 'react';
import CommandCenter from '@/components/CommandCenter';

export const metadata: Metadata = {
  title: 'Command center — Omnibot Buddy',
  description: 'Pipeline, relationships, negotiations and security activity in one place.',
};

export const dynamic = 'force-dynamic';

export default function CommandCenterPage() {
  return (
    <Suspense fallback={<div className="min-h-dvh bg-black" />}>
      <CommandCenter />
    </Suspense>
  );
}
