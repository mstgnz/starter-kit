'use client';

import { useTranslations } from 'next-intl';
import { useState, type FormEvent } from 'react';
import { z } from 'zod';
import { Button, Field, Notice } from '@/app/[locale]/_components/ui';
import { NO_ERRORS, useApiErrors, type FormErrors } from '@/app/[locale]/_components/useApiErrors';
import { formValues, requiredText, validate } from '@/app/[locale]/_components/validate';
import { useRouter } from '@/i18n/navigation';
import { api } from '@/lib/api/browser';
import type { User } from '@/lib/api/types';

const schema = z.object({ name: requiredText, email: requiredText });

export default function InviteForm() {
  const t = useTranslations('invite');
  const tv = useTranslations('validation');
  const router = useRouter();
  const toErrors = useApiErrors();
  const [errors, setErrors] = useState<FormErrors>(NO_ERRORS);
  const [pending, setPending] = useState(false);

  async function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const checked = validate(schema, formValues(e.currentTarget, ['name', 'email']), tv);
    if (!checked.ok) {
      setErrors(checked.errors);
      return;
    }
    setPending(true);
    setErrors(NO_ERRORS);
    try {
      const user = await api.post<User>('/v1/users', checked.data);
      router.push(`/users/${encodeURIComponent(user.id)}`);
    } catch (err) {
      setErrors(toErrors(err));
      setPending(false);
    }
  }

  return (
    <form onSubmit={onSubmit} noValidate className="space-y-4">
      <p className="text-sm text-slate-700">{t('intro')}</p>
      {errors.form && <Notice tone="error">{errors.form}</Notice>}
      <Field id="name" label={t('name')} autoComplete="off" required maxLength={200} error={errors.fields.name} />
      <Field id="email" type="email" label={t('email')} autoComplete="off" required error={errors.fields.email} />
      <Button pending={pending} pendingLabel={t('submitting')}>
        {t('submit')}
      </Button>
    </form>
  );
}
