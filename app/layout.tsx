import type { Metadata } from 'next';
import './globals.css';

export const metadata: Metadata = {
  title: 'COS Operator Console',
  description: 'Operator console for the COS kernel and the cos-qvm simulation engine.',
};

export default function RootLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return (
    <html lang="en">
      <body className="bg-black text-zinc-200 antialiased">{children}</body>
    </html>
  );
}
