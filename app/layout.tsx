import type { Metadata } from 'next';
import './globals.css';

export const metadata: Metadata = {
  title: 'COS Console — ISI Cognitive Web Runtime',
  description: 'ISI cognitive web runtime terminal console.',
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body>{children}</body>
    </html>
  );
}
