import type { Metadata } from 'next';
import { Suspense } from 'react';
import TeamPanel from '@/components/TeamPanel';

export const metadata: Metadata = {
  title: 'Team — Omnibot Buddy',
  description: 'Invite members and manage workspace roles.',
};

export const dynamic = 'force-dynamic';

export default function TeamPage() {
  return (
    <Suspense fallback={<div className="min-h-dvh bg-black" />}>
      <TeamPanel />
    </Suspense>
  );
}
