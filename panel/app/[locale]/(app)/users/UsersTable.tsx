'use client';

import { useTranslations } from 'next-intl';
import { useState } from 'react';
import StatusBadge from '@/app/[locale]/_components/StatusBadge';
import { Button, Notice } from '@/app/[locale]/_components/ui';
import { useApiErrors } from '@/app/[locale]/_components/useApiErrors';
import { Link } from '@/i18n/navigation';
import { api } from '@/lib/api/browser';
import type { User, UserPage } from '@/lib/api/types';

// The first page comes from the server; "load more" follows the keyset cursor.
export default function UsersTable({ first }: { first: UserPage }) {
  const t = useTranslations('users');
  const tc = useTranslations('common');
  const toErrors = useApiErrors();
  const [users, setUsers] = useState<User[]>(first.items);
  const [cursor, setCursor] = useState<string | null>(first.pagination.next_cursor);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function loadMore() {
    if (cursor === null) return;
    setPending(true);
    setError(null);
    try {
      const page = await api.get<UserPage>(`/v1/users?${new URLSearchParams({ after: cursor }).toString()}`);
      setUsers((prev) => [...prev, ...page.items]);
      setCursor(page.pagination.next_cursor);
    } catch (err) {
      setError(toErrors(err).form);
    } finally {
      setPending(false);
    }
  }

  if (users.length === 0) return <p className="text-sm text-slate-600">{t('empty')}</p>;

  return (
    <div className="space-y-4">
      <div className="overflow-x-auto rounded-lg border border-slate-200 bg-white">
        <table className="w-full text-left text-sm">
          <thead className="border-b border-slate-200 bg-slate-50 text-slate-600">
            <tr>
              <th scope="col" className="px-4 py-2 font-medium">
                {t('name')}
              </th>
              <th scope="col" className="px-4 py-2 font-medium">
                {t('email')}
              </th>
              <th scope="col" className="px-4 py-2 font-medium">
                {t('status')}
              </th>
            </tr>
          </thead>
          <tbody>
            {users.map((u) => (
              <tr key={u.id} className="border-b border-slate-100 last:border-0">
                <td className="px-4 py-2">
                  <Link href={`/users/${encodeURIComponent(u.id)}`} className="font-medium underline-offset-2 hover:underline">
                    {u.name}
                  </Link>
                  {u.is_superuser && <span className="ml-2 text-xs text-slate-500">{t('superuser')}</span>}
                </td>
                <td className="px-4 py-2 text-slate-700">{u.email}</td>
                <td className="px-4 py-2">
                  <StatusBadge status={u.status} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {error && <Notice tone="error">{error}</Notice>}
      {cursor !== null && (
        <Button type="button" variant="secondary" onClick={loadMore} pending={pending} pendingLabel={t('loadingMore')}>
          {tc('loadMore')}
        </Button>
      )}
    </div>
  );
}
