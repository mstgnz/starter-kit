import type { Metadata } from 'next';
import { getTranslations } from 'next-intl/server';
import { Link } from '@/i18n/navigation';

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations('forbidden');
  return { title: t('title') };
}

// A signed-in user lands here when a page needs a permission they do not hold.
export default async function ForbiddenPage() {
  const t = await getTranslations('forbidden');
  return (
    <main className="mx-auto max-w-lg p-6">
      <h1 className="text-xl font-semibold">{t('title')}</h1>
      <p className="mt-2 text-sm text-slate-700">{t('body')}</p>
      <Link href="/" className="mt-4 inline-block text-sm font-medium underline">
        {t('home')}
      </Link>
    </main>
  );
}
