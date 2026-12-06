import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { getFormatter, getTranslations } from 'next-intl/server';
import StatusBadge from '@/app/[locale]/_components/StatusBadge';
import { Card } from '@/app/[locale]/_components/ui';
import { Link } from '@/i18n/navigation';
import { ApiError } from '@/lib/api/errors';
import { serverGet } from '@/lib/api/server';
import { PERMISSIONS, type Role, type UserDetail } from '@/lib/api/types';
import { requirePermission } from '@/lib/auth/guards';
import { can } from '@/lib/auth/permissions';
import ResendInvite from './ResendInvite';
import RolesForm from './RolesForm';
import UserForm from './UserForm';

async function loadUser(id: string): Promise<UserDetail> {
  try {
    return await serverGet<UserDetail>(`/v1/users/${encodeURIComponent(id)}`);
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) notFound();
    throw err;
  }
}

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations('users');
  return { title: t('title') };
}

// Each section shows only when the caller holds its permission; the API checks each
// action again and refuses what the caller may not do to this account.
export default async function UserPage({ params }: PageProps<'/[locale]/users/[id]'>) {
  const me = await requirePermission(PERMISSIONS.usersRead);
  const { id } = await params;
  const canAssign = can(me, PERMISSIONS.usersAssignRoles) && can(me, PERMISSIONS.rolesRead);
  const [detail, roles] = await Promise.all([
    loadUser(id),
    canAssign ? serverGet<Role[]>('/v1/roles') : Promise.resolve<Role[]>([]),
  ]);
  const { user } = detail;
  const t = await getTranslations('userDetail');
  const format = await getFormatter();

  return (
    <div className="max-w-2xl space-y-6">
      <Link href="/users" className="text-sm underline">
        {t('back')}
      </Link>
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">{user.name}</h1>
        <StatusBadge status={user.status} />
      </div>
      {user.is_superuser && <p className="text-sm text-slate-600">{t('superuser')}</p>}

      <Card title={t('details')}>
        <dl className="mb-6 grid grid-cols-[8rem_1fr] gap-y-2 text-sm">
          <dt className="text-slate-500">{t('email')}</dt>
          <dd>{user.email}</dd>
          <dt className="text-slate-500">{t('createdAt')}</dt>
          <dd>{format.dateTime(new Date(user.created_at), { dateStyle: 'medium', timeStyle: 'short' })}</dd>
        </dl>
        {can(me, PERMISSIONS.usersUpdate) && <UserForm user={user} />}
      </Card>

      {user.status === 'invited' && can(me, PERMISSIONS.usersInvite) && (
        <Card title={t('invitation')}>
          <ResendInvite userId={user.id} />
        </Card>
      )}

      {canAssign && (
        <Card title={t('roles')}>
          <RolesForm userId={user.id} roles={roles} assigned={detail.roles} />
        </Card>
      )}
    </div>
  );
}
