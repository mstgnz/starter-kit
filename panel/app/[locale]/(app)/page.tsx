import type { Metadata } from 'next';
import { getTranslations } from 'next-intl/server';
import { Card } from '@/app/[locale]/_components/ui';
import { requireMe } from '@/lib/auth/guards';

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations('home');
  return { title: t('title') };
}

export default async function HomePage() {
  const me = await requireMe();
  const t = await getTranslations('home');
  return (
    <div className="max-w-2xl space-y-6">
      <div>
        <h1 className="text-xl font-semibold">{t('welcome', { name: me.user.name })}</h1>
        <p className="mt-1 text-sm text-slate-600">{t('intro')}</p>
      </div>
      <Card title={t('permissions')}>
        {me.permissions.length === 0 ? (
          <p className="text-sm text-slate-600">{t('noPermissions')}</p>
        ) : (
          <ul className="flex flex-wrap gap-2">
            {me.permissions.map((p) => (
              <li key={p} className="rounded-full bg-slate-100 px-3 py-1 font-mono text-xs">
                {p}
              </li>
            ))}
          </ul>
        )}
      </Card>
    </div>
  );
}
