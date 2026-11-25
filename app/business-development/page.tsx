import type { Metadata } from 'next';
import { BusinessDevWorkspace } from '@/components/ShellPages';

export const metadata: Metadata = {
  title: 'ISI — Business Development Intelligence',
  description: 'Strategic matching, pipeline forecasting, proposals, follow-ups and approval-gated campaigns.',
};

export const dynamic = 'force-dynamic';

export default function BusinessDevelopmentPage() {
  return (
    <main className="min-h-dvh w-full bg-black">
      <BusinessDevWorkspace />
    </main>
  );
}
