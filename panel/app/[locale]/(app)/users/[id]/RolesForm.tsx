'use client';

import { useTranslations } from 'next-intl';
import { useState, type FormEvent } from 'react';
import { Button, Notice } from '@/app/[locale]/_components/ui';
import { NO_ERRORS, useApiErrors, type FormErrors } from '@/app/[locale]/_components/useApiErrors';
import { useRouter } from '@/i18n/navigation';
import { api } from '@/lib/api/browser';
import type { Role } from '@/lib/api/types';

type Props = { userId: string; roles: Role[]; assigned: string[] };

// Replaces the user's roles with the checked ones; none checked removes them all.
export default function RolesForm({ userId, roles, assigned }: Props) {
  const t = useTranslations('userDetail');
  const router = useRouter();
  const toErrors = useApiErrors();
  const [errors, setErrors] = useState<FormErrors>(NO_ERRORS);
  const [pending, setPending] = useState(false);
  const [saved, setSaved] = useState(false);

  if (roles.length === 0) return <p className="text-sm text-slate-600">{t('noRoles')}</p>;

  async function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setSaved(false);
    const keys = new FormData(e.currentTarget).getAll('roles').filter((v): v is string => typeof v === 'string');
    setPending(true);
    setErrors(NO_ERRORS);
    try {
      await api.put<{ roles: string[] }>(`/v1/users/${encodeURIComponent(userId)}/roles`, { roles: keys });
      setSaved(true);
      router.refresh();
    } catch (err) {
      setErrors(toErrors(err));
    } finally {
      setPending(false);
    }
  }

  return (
    <form onSubmit={onSubmit} className="space-y-4">
      <p className="text-sm text-slate-700">{t('rolesIntro')}</p>
      {errors.form && <Notice tone="error">{errors.form}</Notice>}
      {errors.fields.roles && <Notice tone="error">{errors.fields.roles}</Notice>}
      {saved && <Notice tone="success">{t('rolesSaved')}</Notice>}
      <fieldset className="space-y-2">
        <legend className="sr-only">{t('roles')}</legend>
        {roles.map((role) => (
          <label key={role.key} className="flex items-start gap-3 text-sm">
            <input
              type="checkbox"
              name="roles"
              value={role.key}
              defaultChecked={assigned.includes(role.key)}
              className="mt-1"
            />
            <span>
              <span className="font-medium">{role.name}</span>
              {role.description && <span className="block text-slate-600">{role.description}</span>}
            </span>
          </label>
        ))}
      </fieldset>
      <Button pending={pending} pendingLabel={t('saving')}>
        {t('rolesSave')}
      </Button>
    </form>
  );
}
