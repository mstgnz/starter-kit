import type { MetadataRoute } from 'next';

// The panel is for signed-in staff; nothing in it is for search engines. Every response
// also carries X-Robots-Tag: noindex (proxy.ts).
export default function robots(): MetadataRoute.Robots {
  return { rules: { userAgent: '*', disallow: '/' } };
}
