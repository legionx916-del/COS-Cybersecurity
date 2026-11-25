import type { Metadata } from 'next';
import BusinessDevPanel from '@/components/BusinessDevPanel';

export const metadata: Metadata = {
  title: 'ISI — Business Development Intelligence',
  description: 'Strategic matching, pipeline forecasting, proposals, follow-ups and approval-gated campaigns.',
};

export const dynamic = 'force-dynamic';

export default async function BusinessDevelopmentPage({
  searchParams,
}: {
  searchParams: Promise<{ ws?: string }>;
}) {
  const params = await searchParams;
  const workspace = typeof params.ws === 'string' ? params.ws : '';
  return (
    <main className="min-h-dvh w-full bg-black">
      <BusinessDevPanel initialWorkspace={workspace === 'default' ? '' : workspace} />
    </main>
  );
}
