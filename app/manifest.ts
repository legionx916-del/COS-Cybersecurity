import type { MetadataRoute } from 'next';

/**
 * Installable ISI.
 *
 * Add to home screen and ISI opens standalone — no browser chrome, buddy in the corner, launcher one
 * tap away. The same build runs from Termux over loopback, so the installed app and the local server
 * are the same thing.
 */
export default function manifest(): MetadataRoute.Manifest {
  return {
    name: 'ISI · Intelligent Systems Interface',
    short_name: 'ISI',
    description:
      'CrewAI, AutoGen and Swarm behind one floating assistant, with every AI on the device one tap away.',
    start_url: '/',
    scope: '/',
    display: 'standalone',
    orientation: 'portrait',
    background_color: '#05080a',
    theme_color: '#05080a',
    categories: ['productivity', 'utilities'],
    icons: [
      { src: '/icon-192.png', sizes: '192x192', type: 'image/png', purpose: 'any' },
      { src: '/icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'any' },
      { src: '/icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
      { src: '/icon.svg', sizes: 'any', type: 'image/svg+xml', purpose: 'any' },
    ],
  };
}
