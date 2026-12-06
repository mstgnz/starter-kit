import type { Metadata } from 'next';
import { getTranslations } from 'next-intl/server';
import { Card } from '@/app/[locale]/_components/ui';
import { Link } from '@/i18n/navigation';
import { PERMISSIONS } from '@/lib/api/types';
import { requirePermission } from '@/lib/auth/guards';
import InviteForm from './InviteForm';

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations('invite');
  return { title: t('title') };
}

export default async function InvitePage() {
  await requirePermission(PERMISSIONS.usersInvite);
  const t = await getTranslations('invite');
  const tu = await getTranslations('userDetail');
  return (
    <div className="max-w-xl space-y-6">
      <Link href="/users" className="text-sm underline">
        {tu('back')}
      </Link>
      <h1 className="text-xl font-semibold">{t('title')}</h1>
      <Card>
        <InviteForm />
      </Card>
    </div>
  );
}
