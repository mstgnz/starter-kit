import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { connection } from 'next/server';
import { hasLocale, NextIntlClientProvider } from 'next-intl';
import { getTranslations } from 'next-intl/server';
import LocaleSwitcher from '@/components/LocaleSwitcher';
import { Link } from '@/i18n/navigation';
import { routing } from '@/i18n/routing';
import { siteConfig } from '@/lib/config';
import { robotsMeta } from '@/lib/seo';
import '../globals.css';

// The site-wide metadata. A page adds its own (lib/seo.ts pageMetadata); robots and twitter
// stay as set here, because no page sets them.
export async function generateMetadata(): Promise<Metadata> {
  // SITE_URL is read per request, never at build.
  await connection();
  const { siteUrl, indexable } = siteConfig();
  const t = await getTranslations('meta');
  return {
    metadataBase: new URL(siteUrl),
    title: { default: t('siteName'), template: `%s · ${t('siteName')}` },
    description: t('description'),
    robots: robotsMeta(indexable),
    twitter: { card: 'summary_large_image' },
  };
}

export default async function LocaleLayout({ children, params }: LayoutProps<'/[locale]'>) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  // Every page renders per request: the CSP nonce is new on each one, so none may be
  // prerendered at build time (Next.js CSP guide).
  await connection();
  const t = await getTranslations();
  // A string, so the message does not format it as a number (2,026).
  const year = String(new Date().getUTCFullYear());

  return (
    <html lang={locale}>
      <body className="flex min-h-dvh flex-col">
        <NextIntlClientProvider>
          <a
            href="#main"
            className="sr-only focus:not-sr-only focus:absolute focus:left-4 focus:top-4 focus:rounded-md focus:bg-white focus:px-3 focus:py-2"
          >
            {t('nav.skip')}
          </a>
          <header className="border-b border-slate-200">
            <div className="mx-auto flex max-w-5xl items-center justify-between px-6 py-4">
              <Link href="/" className="text-lg font-semibold">
                {t('meta.siteName')}
              </Link>
              <LocaleSwitcher />
            </div>
          </header>
          <main id="main" className="flex-1">
            {children}
          </main>
          <footer className="border-t border-slate-200">
            <p className="mx-auto max-w-5xl px-6 py-6 text-sm text-slate-600">
              {t('footer.rights', { year, siteName: t('meta.siteName') })}
            </p>
          </footer>
        </NextIntlClientProvider>
      </body>
    </html>
  );
}
