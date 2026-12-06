import type { Metadata } from 'next';
import { getTranslations } from 'next-intl/server';
import { Link } from '@/i18n/navigation';
import { serverGet } from '@/lib/api/server';
import { PERMISSIONS, type UserPage } from '@/lib/api/types';
import { requirePermission } from '@/lib/auth/guards';
import { can } from '@/lib/auth/permissions';
import UsersTable from './UsersTable';

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations('users');
  return { title: t('title') };
}

export default async function UsersPage() {
  const me = await requirePermission(PERMISSIONS.usersRead);
  const t = await getTranslations('users');
  const first = await serverGet<UserPage>('/v1/users');

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h1 className="text-xl font-semibold">{t('title')}</h1>
        {can(me, PERMISSIONS.usersInvite) && (
          <Link href="/users/invite" className="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-700">
            {t('invite')}
          </Link>
        )}
      </div>
      <UsersTable first={first} />
    </div>
  );
}
