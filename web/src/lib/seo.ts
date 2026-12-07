import type { Metadata, MetadataRoute } from 'next';
import { type Locale, routing } from '@/i18n/routing';

// The indexable pages, as paths without the locale prefix. seo.test.ts keeps this list
// equal to the page files under src/app/[locale], so the sitemap cannot miss a page.
export const PAGES = ['/'] as const;

// The Open Graph locale of each site locale.
const OG_LOCALES = { en: 'en_US', tr: 'tr_TR' } as const satisfies Record<Locale, string>;

// localizedUrl is the absolute URL of path in locale: https://www.example.com/tr/about.
// siteUrl is an origin with no trailing slash (lib/config.ts); path starts with a slash.
export function localizedUrl(siteUrl: string, locale: Locale, path: string): string {
  return `${siteUrl}/${locale}${path === '/' ? '' : path}`;
}

export type Alternates = { canonical: string; languages: Record<string, string> };

// alternates gives a page's canonical URL and its hreflang links: one per locale, and
// x-default, the default locale, for a visitor whose language the site does not have.
// They are built from SITE_URL, never from the request host.
export function alternates(siteUrl: string, locale: Locale, path: string): Alternates {
  const languages: Record<string, string> = {};
  for (const l of routing.locales) languages[l] = localizedUrl(siteUrl, l, path);
  languages['x-default'] = localizedUrl(siteUrl, routing.defaultLocale, path);
  return { canonical: localizedUrl(siteUrl, locale, path), languages };
}

// pageMetadata is a page's own metadata. Next.js replaces a nested field such as
// openGraph whole rather than merging it with the layout's, so the page sends all of it.
// The image comes from [locale]/opengraph-image.tsx, which applies while openGraph has none.
export function pageMetadata(args: {
  siteUrl: string;
  locale: Locale;
  path: string;
  siteName: string;
  title: string;
  description: string;
}): Metadata {
  const links = alternates(args.siteUrl, args.locale, args.path);
  return {
    title: args.title,
    description: args.description,
    alternates: links,
    openGraph: {
      type: 'website',
      siteName: args.siteName,
      locale: OG_LOCALES[args.locale],
      alternateLocale: routing.locales.filter((l) => l !== args.locale).map((l) => OG_LOCALES[l]),
      url: links.canonical,
      title: args.title,
      description: args.description,
    },
  };
}

// sitemapEntries lists every page in every locale, each with its hreflang links.
export function sitemapEntries(siteUrl: string): MetadataRoute.Sitemap {
  return PAGES.flatMap((path) =>
    routing.locales.map((locale) => ({
      url: localizedUrl(siteUrl, locale, path),
      alternates: { languages: alternates(siteUrl, locale, path).languages },
    })),
  );
}

// The answers below keep a site that is not indexable (lib/config.ts) out of search results.
// Proxy's X-Robots-Tag gives the same answer as robotsMeta.

// sitemapFor is sitemap.xml: empty outside production, so a sitemap found by chance on
// staging names no page.
export function sitemapFor(siteUrl: string, indexable: boolean): MetadataRoute.Sitemap {
  return indexable ? sitemapEntries(siteUrl) : [];
}

// robotsRules is robots.txt. Every environment lets crawlers fetch pages: a search engine
// reads a page's noindex only when it may fetch the page, and a blocked URL can still be
// listed bare. Only production names the sitemap.
export function robotsRules(siteUrl: string, indexable: boolean): MetadataRoute.Robots {
  const rules = { userAgent: '*', allow: '/' };
  return indexable ? { rules, sitemap: `${siteUrl}/sitemap.xml` } : { rules };
}

// robotsMeta is the robots metadata of every page.
export function robotsMeta(indexable: boolean): { index: boolean; follow: boolean } {
  return { index: indexable, follow: indexable };
}
