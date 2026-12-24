import type { Metadata, Viewport } from 'next';
import './globals.css';
import SiteNav from '@/components/SiteNav';
import ISIBuddy from '@/components/ISIBuddy';

export const metadata: Metadata = {
  title: 'ISI · COS-Cybersecurity',
  description:
    'ISI partner desk: sell custom cybersecurity to businesses, find the accounts most likely to buy, and reach every AI on the device from one floating assistant.',
  applicationName: 'ISI',
  manifest: '/manifest.webmanifest',
  appleWebApp: { capable: true, title: 'ISI', statusBarStyle: 'black-translucent' },
  icons: {
    icon: [
      { url: '/icon-192.png', sizes: '192x192', type: 'image/png' },
      { url: '/icon-512.png', sizes: '512x512', type: 'image/png' },
      { url: '/icon.svg', type: 'image/svg+xml' },
    ],
    apple: [{ url: '/icon-192.png', sizes: '192x192', type: 'image/png' }],
  },
};

export const viewport: Viewport = {
  themeColor: '#05080a',
  width: 'device-width',
  initialScale: 1,
  viewportFit: 'cover',
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body>
        <SiteNav />
        {children}
        <ISIBuddy />
      </body>
    </html>
  );
}
