'use client';

import { useTranslations } from 'next-intl';
import { useState } from 'react';
import { Button, Notice } from '@/app/[locale]/_components/ui';
import { useApiErrors } from '@/app/[locale]/_components/useApiErrors';
import { api } from '@/lib/api/browser';

// Mails a new set-password link; the API supersedes the previous one.
export default function ResendInvite({ userId }: { userId: string }) {
  const t = useTranslations('userDetail');
  const toErrors = useApiErrors();
  const [pending, setPending] = useState(false);
  const [sent, setSent] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function resend() {
    setPending(true);
    setSent(false);
    setError(null);
    try {
      await api.post(`/v1/users/${encodeURIComponent(userId)}/invite`);
      setSent(true);
    } catch (err) {
      setError(toErrors(err).form);
    } finally {
      setPending(false);
    }
  }

  return (
    <div className="space-y-4">
      <p className="text-sm text-slate-700">{t('invitationIntro')}</p>
      {error && <Notice tone="error">{error}</Notice>}
      {sent && <Notice tone="success">{t('resent')}</Notice>}
      <Button type="button" variant="secondary" onClick={resend} pending={pending} pendingLabel={t('resending')}>
        {t('resend')}
      </Button>
    </div>
  );
}
