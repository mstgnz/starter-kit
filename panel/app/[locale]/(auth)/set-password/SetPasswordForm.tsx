'use client';

import { useLocale, useTranslations } from 'next-intl';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { z } from 'zod';
import { Button, Field, Notice } from '@/app/[locale]/_components/ui';
import { NO_ERRORS, useApiErrors, type FormErrors } from '@/app/[locale]/_components/useApiErrors';
import { formValues, MISMATCH, requiredSecret, validate } from '@/app/[locale]/_components/validate';
import { Link } from '@/i18n/navigation';
import { api } from '@/lib/api/browser';
import { fullLoad } from '@/lib/navigation';

const schema = z
  .object({ password: requiredSecret, confirm: requiredSecret })
  .refine((v) => v.password === v.confirm, { path: ['confirm'], ...MISMATCH });

export default function SetPasswordForm() {
  const t = useTranslations('setPassword');
  const tv = useTranslations('validation');
  const locale = useLocale();
  const toErrors = useApiErrors();
  const token = useRef<string | null>(null);
  const [errors, setErrors] = useState<FormErrors>(NO_ERRORS);
  const [pending, setPending] = useState(false);
  const [missing, setMissing] = useState(false);

  // Read the token once, then take it out of the address bar and the history entry.
  // A second run (Strict Mode) finds the fragment gone and keeps the first read.
  useEffect(() => {
    const fromHash = new URLSearchParams(window.location.hash.slice(1)).get('token');
    if (fromHash) token.current = fromHash;
    if (window.location.hash) {
      window.history.replaceState(window.history.state, '', `${window.location.pathname}${window.location.search}`);
    }
  }, []);

  async function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!token.current) {
      setMissing(true);
      return;
    }
    const checked = validate(schema, formValues(e.currentTarget, ['password', 'confirm']), tv);
    if (!checked.ok) {
      setErrors(checked.errors);
      return;
    }
    setPending(true);
    setErrors(NO_ERRORS);
    try {
      await api.auth('password/complete', { token: token.current, password: checked.data.password });
      fullLoad(`/${locale}/login?notice=passwordSet`);
    } catch (err) {
      setErrors(toErrors(err));
      setPending(false);
    }
  }

  if (missing) {
    return (
      <div className="space-y-4">
        <Notice tone="error">{t('missingToken')}</Notice>
        <Link href="/forgot-password" className="block text-sm underline">
          {t('newLink')}
        </Link>
      </div>
    );
  }

  return (
    <form onSubmit={onSubmit} noValidate className="space-y-4">
      <p className="text-sm text-slate-700">{t('intro')}</p>
      {errors.form && <Notice tone="error">{errors.form}</Notice>}
      <Field
        id="password"
        type="password"
        label={t('password')}
        autoComplete="new-password"
        required
        error={errors.fields.password}
      />
      <Field id="confirm" type="password" label={t('confirm')} autoComplete="new-password" required error={errors.fields.confirm} />
      <Button pending={pending} pendingLabel={t('submitting')}>
        {t('submit')}
      </Button>
    </form>
  );
}
