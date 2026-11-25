import type { Metadata } from 'next';
import './globals.css';

export const metadata: Metadata = {
  title: 'Omnibot Buddy',
  description:
    'Omnibot Buddy enterprise AI platform, powered by ISI infrastructure: outreach, business development, growth intelligence and tenant security.',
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
