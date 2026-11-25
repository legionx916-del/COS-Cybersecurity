import type { Metadata } from 'next';
import { Suspense } from 'react';
import ConnectionsPanel from '@/components/MailboxPanel';

export const metadata: Metadata = {
  title: 'Mailboxes — Omnibot Buddy',
  description: 'User-authorized Gmail, Outlook and SMTP connections per workspace.',
};

export const dynamic = 'force-dynamic';

export default function ConnectionsPage() {
  return (
    <Suspense fallback={<div className="min-h-dvh bg-black" />}>
      <ConnectionsPanel />
    </Suspense>
  );
}
