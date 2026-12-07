import type { MetadataRoute } from 'next';
import { connection } from 'next/server';
import { siteConfig } from '@/lib/config';
import { robotsRules } from '@/lib/seo';

// A robots file is cached at build unless it uses a request-time API, which would freeze
// the build's environment into every image.
export default async function robots(): Promise<MetadataRoute.Robots> {
  await connection();
  const { siteUrl, indexable } = siteConfig();
  return robotsRules(siteUrl, indexable);
}
