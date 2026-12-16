import type { NextConfig } from 'next';
const production = process.env.NODE_ENV === 'production';
const backend = process.env.GC_API_ORIGIN || 'http://127.0.0.1:8080';
const config: NextConfig = {
  output: production ? 'export' : undefined,
  images: { unoptimized: true },
  ...(!production ? { async rewrites() { return [
    { source: '/api/:path*', destination: `${backend}/api/:path*` },
    { source: '/qr/:path*', destination: `${backend}/qr/:path*` },
    { source: '/admin.html', destination: '/admin' },
  ]; } } : {}),
};
export default config;
