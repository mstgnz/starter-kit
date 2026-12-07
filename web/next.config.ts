import type { NextConfig } from 'next';
import createNextIntlPlugin from 'next-intl/plugin';

const withNextIntl = createNextIntlPlugin('./src/i18n/request.ts');

const nextConfig: NextConfig = {
  output: 'standalone',
  poweredByHeader: false,
  reactStrictMode: true,
  experimental: {
    // Cached routes (the Open Graph image) stay in memory: the image's files belong to root
    // and the server runs as node, so a write to .next/server fails with EACCES.
    isrFlushToDisk: false,
  },
};

export default withNextIntl(nextConfig);
