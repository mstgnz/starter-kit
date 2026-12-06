'use client';

import { useTranslations } from 'next-intl';
import { useState, type FormEvent } from 'react';
import { z } from 'zod';
import { Button, Field, Notice, SelectField } from '@/app/[locale]/_components/ui';
import { NO_ERRORS, useApiErrors, type FormErrors } from '@/app/[locale]/_components/useApiErrors';
import { formValues, requiredText, validate } from '@/app/[locale]/_components/validate';
import { useRouter } from '@/i18n/navigation';
import { api } from '@/lib/api/browser';
import type { User } from '@/lib/api/types';
import { userChanges } from './user-changes';

const schema = z.object({ name: requiredText, status: z.string() });

// Renames the user or moves it between active and disabled. Only the fields that changed
// are sent; the API decides whether this caller may change this account.
export default function UserForm({ user }: { user: User }) {
  const t = useTranslations('userDetail');
  const ts = useTranslations('status');
  const tv = useTranslations('validation');
  const router = useRouter();
  const toErrors = useApiErrors();
  const [errors, setErrors] = useState<FormErrors>(NO_ERRORS);
  const [pending, setPending] = useState(false);
  const [saved, setSaved] = useState(false);

  // An invited account becomes active only by setting its password, so "invited" is shown
  // as the current value but cannot be chosen; the browser then leaves status out of the
  // form data, which userChanges reads as no change.
  const options = [
    ...(user.status === 'invited' ? [{ value: 'invited', label: ts('invited'), disabled: true }] : []),
    { value: 'active', label: ts('active') },
    { value: 'disabled', label: ts('disabled') },
  ];

  async function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setSaved(false);
    const checked = validate(schema, formValues(e.currentTarget, ['name', 'status']), tv);
    if (!checked.ok) {
      setErrors(checked.errors);
      return;
    }
    const changes = userChanges(user, checked.data);
    if (Object.keys(changes).length === 0) {
      setErrors(NO_ERRORS);
      setSaved(true);
      return;
    }
    setPending(true);
    setErrors(NO_ERRORS);
    try {
      await api.patch<User>(`/v1/users/${encodeURIComponent(user.id)}`, changes);
      setSaved(true);
      router.refresh();
    } catch (err) {
      setErrors(toErrors(err));
    } finally {
      setPending(false);
    }
  }

  return (
    <form onSubmit={onSubmit} noValidate className="space-y-4">
      {errors.form && <Notice tone="error">{errors.form}</Notice>}
      {saved && <Notice tone="success">{t('saved')}</Notice>}
      <Field id="name" label={t('name')} defaultValue={user.name} required maxLength={200} error={errors.fields.name} />
      <SelectField id="status" label={t('status')} options={options} defaultValue={user.status} error={errors.fields.status} />
      <Button pending={pending} pendingLabel={t('saving')}>
        {t('save')}
      </Button>
    </form>
  );
}
