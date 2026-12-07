import type { MetadataRoute } from 'next';
import { connection } from 'next/server';
import { siteConfig } from '@/lib/config';
import { sitemapFor } from '@/lib/seo';

// Rendered per request for the same reason as robots.ts.
export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  await connection();
  const { siteUrl, indexable } = siteConfig();
  return sitemapFor(siteUrl, indexable);
}
