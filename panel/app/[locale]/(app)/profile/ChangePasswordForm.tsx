'use client';

import { useLocale, useTranslations } from 'next-intl';
import { useState, type FormEvent } from 'react';
import { z } from 'zod';
import { Button, Field, Notice } from '@/app/[locale]/_components/ui';
import { NO_ERRORS, useApiErrors, type FormErrors } from '@/app/[locale]/_components/useApiErrors';
import { formValues, MISMATCH, requiredSecret, validate } from '@/app/[locale]/_components/validate';
import { api } from '@/lib/api/browser';
import { fullLoad } from '@/lib/navigation';

const schema = z
  .object({ current_password: requiredSecret, new_password: requiredSecret, confirm: requiredSecret })
  .refine((v) => v.new_password === v.confirm, { path: ['confirm'], ...MISMATCH });

// A password change ends every session of the user, this one included, so a success
// clears the cookies and opens sign-in.
export default function ChangePasswordForm() {
  const t = useTranslations('profile');
  const tv = useTranslations('validation');
  const locale = useLocale();
  const toErrors = useApiErrors();
  const [errors, setErrors] = useState<FormErrors>(NO_ERRORS);
  const [pending, setPending] = useState(false);

  async function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const checked = validate(schema, formValues(e.currentTarget, ['current_password', 'new_password', 'confirm']), tv);
    if (!checked.ok) {
      setErrors(checked.errors);
      return;
    }
    setPending(true);
    setErrors(NO_ERRORS);
    try {
      await api.post('/v1/me/password', {
        current_password: checked.data.current_password,
        new_password: checked.data.new_password,
      });
    } catch (err) {
      setErrors(toErrors(err));
      setPending(false);
      return;
    }
    try {
      await api.auth('session/logout');
    } catch {
      // The API already ended the session; the route has cleared the cookies.
    }
    fullLoad(`/${locale}/login?notice=passwordChanged`);
  }

  return (
    <form onSubmit={onSubmit} noValidate className="space-y-4">
      <p className="text-sm text-slate-700">{t('changeIntro')}</p>
      {errors.form && <Notice tone="error">{errors.form}</Notice>}
      <Field
        id="current_password"
        type="password"
        label={t('currentPassword')}
        autoComplete="current-password"
        required
        error={errors.fields.current_password}
      />
      <Field
        id="new_password"
        type="password"
        label={t('newPassword')}
        autoComplete="new-password"
        required
        error={errors.fields.new_password}
      />
      <Field
        id="confirm"
        type="password"
        label={t('confirmPassword')}
        autoComplete="new-password"
        required
        error={errors.fields.confirm}
      />
      <Button pending={pending} pendingLabel={t('submitting')}>
        {t('submit')}
      </Button>
    </form>
  );
}
