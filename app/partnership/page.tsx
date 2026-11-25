import type { Metadata } from 'next';
import { OutreachWorkspace } from '@/components/ShellPages';

export const metadata: Metadata = {
  title: 'ISI — Partnership & Outreach Intelligence',
  description: 'Evidence-backed partnership research, approval-gated outreach and authorized mailbox integrations.',
};

export const dynamic = 'force-dynamic';

export default function PartnershipPage() {
  return (
    <main className="min-h-dvh w-full bg-black">
      <OutreachWorkspace />
    </main>
  );
}
