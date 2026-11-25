import type { Metadata } from 'next';
import TerminalConsole from '@/components/TerminalConsole';

export const metadata: Metadata = {
  title: 'Execution console — Omnibot Buddy',
  description: 'Kernel and simulation execution console for the ISI infrastructure.',
};

export default function ConsolePage() {
  return (
    <main className="flex min-h-dvh w-full flex-col bg-black">
      <TerminalConsole />
    </main>
  );
}
