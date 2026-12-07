import { defineRouting } from 'next-intl/routing';

export const routing = defineRouting({
  locales: ['en', 'tr'],
  defaultLocale: 'en',
  localePrefix: 'always',
  // The public site sets no cookie, so it needs no consent notice; / picks the locale from
  // Accept-Language on every visit.
  localeCookie: false,
  // next-intl builds these Link headers from the request host, which a reverse proxy can
  // change. The pages carry hreflang links built from SITE_URL instead (lib/seo.ts).
  alternateLinks: false,
});

export type Locale = (typeof routing.locales)[number];

export function isLocale(value: string | undefined): value is Locale {
  return routing.locales.some((l) => l === value);
}

// localeOfPath reads the locale prefix of a site path, or the default one.
export function localeOfPath(path: string): Locale {
  const first = path.split(/[/?#]/)[1];
  return isLocale(first) ? first : routing.defaultLocale;
}
