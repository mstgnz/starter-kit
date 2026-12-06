'use client';

import { useTranslations } from 'next-intl';
import { useState, type FormEvent } from 'react';
import { z } from 'zod';
import { Button, Field, Notice } from '@/app/[locale]/_components/ui';
import { NO_ERRORS, useApiErrors, type FormErrors } from '@/app/[locale]/_components/useApiErrors';
import { formValues, requiredText, validate } from '@/app/[locale]/_components/validate';
import { api } from '@/lib/api/browser';

const schema = z.object({ email: requiredText });

// The API answers the same whether or not the address has an account, so the page says
// the same too.
export default function ForgotForm() {
  const t = useTranslations('forgot');
  const tv = useTranslations('validation');
  const toErrors = useApiErrors();
  const [errors, setErrors] = useState<FormErrors>(NO_ERRORS);
  const [pending, setPending] = useState(false);
  const [sent, setSent] = useState(false);

  async function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const checked = validate(schema, formValues(e.currentTarget, ['email']), tv);
    if (!checked.ok) {
      setErrors(checked.errors);
      return;
    }
    setPending(true);
    setErrors(NO_ERRORS);
    try {
      await api.auth('password/forgot', checked.data);
      setSent(true);
    } catch (err) {
      setErrors(toErrors(err));
    } finally {
      setPending(false);
    }
  }

  if (sent) return <Notice tone="success">{t('sent')}</Notice>;

  return (
    <form onSubmit={onSubmit} noValidate className="space-y-4">
      <p className="text-sm text-slate-700">{t('intro')}</p>
      {errors.form && <Notice tone="error">{errors.form}</Notice>}
      <Field id="email" type="email" label={t('email')} autoComplete="email" required error={errors.fields.email} />
      <Button pending={pending} pendingLabel={t('submitting')}>
        {t('submit')}
      </Button>
    </form>
  );
}
