import type { Metadata } from 'next';
import { Suspense } from 'react';
import SignInForm from '@/components/SignInForm';

export const metadata: Metadata = {
  title: 'Sign in — Omnibot Buddy',
  description: 'Sign in to the Omnibot Buddy enterprise workspace.',
};

export const dynamic = 'force-dynamic';

export default function SignInPage() {
  return (
    <main className="grid min-h-dvh place-items-center bg-black px-4 py-10">
      <Suspense fallback={<p className="text-xs uppercase tracking-[0.3em] text-zinc-500">Loading…</p>}>
        <SignInForm />
      </Suspense>
    </main>
  );
}
