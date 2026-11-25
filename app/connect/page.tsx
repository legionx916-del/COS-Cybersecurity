import type { Metadata } from 'next';
import ConnectionsPanel from '@/components/ConnectionsPanel';

export const metadata: Metadata = {
  title: 'ISI — Universal AI Connections',
  description: 'Discovery, authentication, capability negotiation and verification for AI connections.',
};

export const dynamic = 'force-dynamic';

export default function ConnectionsPage() {
  return (
    <main className="min-h-dvh w-full bg-black">
      <ConnectionsPanel />
    </main>
  );
}
