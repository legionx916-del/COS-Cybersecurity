import type { NextConfig } from 'next';

// The cloud preview host is supplied per process at dev time; never blanket-allow it.
const previewHost = process.env.PREVIEW_HOST;

const nextConfig: NextConfig = previewHost ? { allowedDevOrigins: [previewHost] } : {};

export default nextConfig;
