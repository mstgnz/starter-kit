import { getTranslations } from 'next-intl/server';
import { Link } from '@/i18n/navigation';

export default async function NotFound() {
  const t = await getTranslations('notFound');
  return (
    <div className="mx-auto max-w-lg px-6 py-20">
      <h1 className="text-2xl font-semibold">{t('title')}</h1>
      <p className="mt-2 text-slate-700">{t('body')}</p>
      <Link href="/" className="mt-6 inline-block font-medium underline">
        {t('home')}
      </Link>
    </div>
  );
}
