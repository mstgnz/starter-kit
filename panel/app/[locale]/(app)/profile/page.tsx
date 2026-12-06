import type { Metadata } from 'next';
import { getTranslations } from 'next-intl/server';
import { Card } from '@/app/[locale]/_components/ui';
import { requireMe } from '@/lib/auth/guards';
import ChangePasswordForm from './ChangePasswordForm';

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations('profile');
  return { title: t('title') };
}

export default async function ProfilePage() {
  const me = await requireMe();
  const t = await getTranslations('profile');
  return (
    <div className="max-w-xl space-y-6">
      <h1 className="text-xl font-semibold">{t('title')}</h1>
      <Card title={t('account')}>
        <dl className="grid grid-cols-[8rem_1fr] gap-y-2 text-sm">
          <dt className="text-slate-500">{t('name')}</dt>
          <dd>{me.user.name}</dd>
          <dt className="text-slate-500">{t('email')}</dt>
          <dd>{me.user.email}</dd>
        </dl>
      </Card>
      <Card title={t('changePassword')}>
        <ChangePasswordForm />
      </Card>
    </div>
  );
}
