import type { Metadata } from 'next';
import { connection } from 'next/server';
import { getLocale, getTranslations } from 'next-intl/server';
import { siteConfig } from '@/lib/config';
import { pageMetadata } from '@/lib/seo';

const FEATURES = ['api', 'panel', 'site'] as const;

export async function generateMetadata(): Promise<Metadata> {
  await connection();
  const t = await getTranslations('meta');
  return pageMetadata({
    siteUrl: siteConfig().siteUrl,
    locale: await getLocale(),
    path: '/',
    siteName: t('siteName'),
    // The layout's title template reaches child segments only, not this page beside it,
    // so the home page writes the template's form itself.
    title: `${t('tagline')} · ${t('siteName')}`,
    description: t('description'),
  });
}

export default async function HomePage() {
  const t = await getTranslations('home');
  return (
    <>
      <section className="mx-auto max-w-5xl px-6 py-20">
        <h1 className="max-w-3xl text-4xl font-semibold tracking-tight sm:text-5xl">{t('title')}</h1>
        <p className="mt-6 max-w-2xl text-lg text-slate-600">{t('lead')}</p>
      </section>
      <section aria-labelledby="features" className="border-t border-slate-200 bg-slate-50">
        <div className="mx-auto max-w-5xl px-6 py-16">
          <h2 id="features" className="text-2xl font-semibold">
            {t('featuresTitle')}
          </h2>
          <ul className="mt-8 grid gap-6 sm:grid-cols-3">
            {FEATURES.map((key) => (
              <li key={key} className="rounded-lg border border-slate-200 bg-white p-6">
                <h3 className="font-semibold">{t(`features.${key}.title`)}</h3>
                <p className="mt-2 text-sm text-slate-600">{t(`features.${key}.body`)}</p>
              </li>
            ))}
          </ul>
        </div>
      </section>
    </>
  );
}
