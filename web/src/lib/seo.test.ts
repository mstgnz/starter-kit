import { readdirSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { routing } from '@/i18n/routing';
import {
  alternates,
  localizedUrl,
  PAGES,
  pageMetadata,
  robotsMeta,
  robotsRules,
  sitemapEntries,
  sitemapFor,
} from './seo';

const SITE = 'https://www.example.com';
const LOCALE_DIR = path.join(import.meta.dirname, '../app/[locale]');

// pagePaths walks src/app/[locale] for page files and returns their paths without the
// locale: route groups are dropped, and the catch-all, which only renders 404, is skipped.
function pagePaths(): string[] {
  const files = readdirSync(LOCALE_DIR, { recursive: true, encoding: 'utf8' }).filter(
    (f) => path.basename(f) === 'page.tsx',
  );
  return files
    .map((f) => path.dirname(f).split(path.sep).filter((s) => s !== '.'))
    .filter((segments) => !segments.some((s) => s.startsWith('[...')))
    .map((segments) => `/${segments.filter((s) => !/^\(.+\)$/.test(s)).join('/')}`);
}

describe('PAGES', () => {
  it('lists exactly the page files under [locale]', () => {
    const found = pagePaths();
    expect(found.length).toBeGreaterThanOrEqual(1);
    // A dynamic page ([slug]) needs its own sitemap source; it fails here until it has one.
    for (const p of found) expect(p, p).not.toContain('[');
    expect(new Set(found)).toEqual(new Set(PAGES));
  });
});

describe('localizedUrl', () => {
  it('puts the locale first and never ends the home page with a slash', () => {
    expect(localizedUrl(SITE, 'en', '/')).toBe('https://www.example.com/en');
    expect(localizedUrl(SITE, 'tr', '/about')).toBe('https://www.example.com/tr/about');
  });
});

describe('alternates', () => {
  const links = alternates(SITE, 'tr', '/about');

  it('makes the page in its own locale canonical', () => {
    expect(links.canonical).toBe('https://www.example.com/tr/about');
  });

  it('links every locale and points x-default at the default locale', () => {
    expect(links.languages).toEqual({
      en: 'https://www.example.com/en/about',
      tr: 'https://www.example.com/tr/about',
      'x-default': 'https://www.example.com/en/about',
    });
  });

  it('covers every routing locale', () => {
    for (const l of routing.locales) expect(links.languages[l], l).toBeDefined();
  });
});

describe('pageMetadata', () => {
  const meta = pageMetadata({ siteUrl: SITE, locale: 'tr', path: '/', siteName: 'Starter', title: 'T', description: 'D' });

  it('sends the whole Open Graph block, which Next.js does not merge with the layout', () => {
    expect(meta.openGraph).toEqual({
      type: 'website',
      siteName: 'Starter',
      locale: 'tr_TR',
      alternateLocale: ['en_US'],
      url: 'https://www.example.com/tr',
      title: 'T',
      description: 'D',
    });
  });

  it('leaves the image to opengraph-image.tsx', () => {
    expect(meta.openGraph).not.toHaveProperty('images');
  });

  it('carries the canonical and hreflang links', () => {
    expect(meta.alternates).toEqual(alternates(SITE, 'tr', '/'));
  });
});

describe('sitemapEntries', () => {
  const entries = sitemapEntries(SITE);

  it('lists every page in every locale once', () => {
    expect(entries).toHaveLength(PAGES.length * routing.locales.length);
    expect(new Set(entries.map((e) => e.url)).size).toBe(entries.length);
  });

  it('gives each entry its hreflang links', () => {
    expect(entries[0]).toEqual({
      url: 'https://www.example.com/en',
      alternates: { languages: alternates(SITE, 'en', '/').languages },
    });
  });

  it('builds no URL with a double slash after the origin', () => {
    for (const e of entries) expect(e.url.slice('https://'.length), e.url).not.toContain('//');
  });
});

describe('indexing', () => {
  it('lists every page in the sitemap of an indexable site only', () => {
    expect(sitemapFor(SITE, true)).toEqual(sitemapEntries(SITE));
    expect(sitemapFor(SITE, false)).toEqual([]);
  });

  it('names the sitemap in robots.txt of an indexable site only', () => {
    expect(robotsRules(SITE, true)).toEqual({
      rules: { userAgent: '*', allow: '/' },
      sitemap: 'https://www.example.com/sitemap.xml',
    });
    expect(robotsRules(SITE, false)).toEqual({ rules: { userAgent: '*', allow: '/' } });
  });

  // A crawler reads a page's noindex only when robots.txt lets it fetch the page.
  it.each([true, false])('never blocks crawling (indexable %s)', (indexable) => {
    expect(JSON.stringify(robotsRules(SITE, indexable))).not.toContain('disallow');
  });

  it('marks pages noindex and nofollow unless the site is indexable', () => {
    expect(robotsMeta(true)).toEqual({ index: true, follow: true });
    expect(robotsMeta(false)).toEqual({ index: false, follow: false });
  });
});
