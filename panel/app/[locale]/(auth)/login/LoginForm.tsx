'use client';

import { useLocale, useTranslations } from 'next-intl';
import { useState, type FormEvent } from 'react';
import { z } from 'zod';
import { Button, Field, Notice } from '@/app/[locale]/_components/ui';
import { NO_ERRORS, useApiErrors, type FormErrors } from '@/app/[locale]/_components/useApiErrors';
import { formValues, requiredSecret, requiredText, validate } from '@/app/[locale]/_components/validate';
import { api } from '@/lib/api/browser';
import { pageTarget } from '@/lib/auth/redirect';
import { fullLoad } from '@/lib/navigation';

const schema = z.object({ email: requiredText, password: requiredSecret });

// target is where to go after sign-in. It is sanitized here as well as on the page, so the
// form stays safe wherever it is rendered (security.md §1).
export default function LoginForm({ target }: { target: string }) {
  const t = useTranslations('login');
  const locale = useLocale();
  const tv = useTranslations('validation');
  const toErrors = useApiErrors();
  const [errors, setErrors] = useState<FormErrors>(NO_ERRORS);
  const [pending, setPending] = useState(false);

  async function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const checked = validate(schema, formValues(e.currentTarget, ['email', 'password']), tv);
    if (!checked.ok) {
      setErrors(checked.errors);
      return;
    }
    setPending(true);
    setErrors(NO_ERRORS);
    try {
      await api.auth('login', checked.data);
      fullLoad(pageTarget(target, locale));
    } catch (err) {
      setErrors(toErrors(err));
      setPending(false);
    }
  }

  return (
    <form onSubmit={onSubmit} noValidate className="space-y-4">
      {errors.form && <Notice tone="error">{errors.form}</Notice>}
      <Field id="email" type="email" label={t('email')} autoComplete="username" required error={errors.fields.email} />
      <Field
        id="password"
        type="password"
        label={t('password')}
        autoComplete="current-password"
        required
        error={errors.fields.password}
      />
      <Button pending={pending} pendingLabel={t('submitting')}>
        {t('submit')}
      </Button>
    </form>
  );
}
