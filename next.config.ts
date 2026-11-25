import type { NextConfig } from 'next';

/**
 * Next.js blocks dev-only resources (HMR, dev chunks) from origins it does not
 * know about. Hosted previews terminate TLS on a different hostname than the
 * one the dev server binds, so the allowlist is supplied per process instead of
 * being committed: COS_DEV_ALLOWED_ORIGINS is a comma-separated list of hosts
 * (no scheme), for example "preview.example.dev".
 */
const allowedDevOrigins = (process.env.COS_DEV_ALLOWED_ORIGINS ?? '')
  .split(',')
  .map((origin) => origin.trim())
  .filter(Boolean);

const nextConfig: NextConfig = {
  allowedDevOrigins,
};

export default nextConfig;
