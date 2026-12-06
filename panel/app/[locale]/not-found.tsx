import { getTranslations } from 'next-intl/server';
import { Link } from '@/i18n/navigation';

export default async function NotFound() {
  const t = await getTranslations('notFound');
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
