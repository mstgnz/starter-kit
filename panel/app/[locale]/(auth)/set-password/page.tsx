import type { Metadata } from 'next';
import { getTranslations } from 'next-intl/server';
import { Card } from '@/app/[locale]/_components/ui';
import SetPasswordForm from './SetPasswordForm';

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations('setPassword');
  return { title: t('title') };
}

// The invite and reset mails link here with the token in the fragment
// (/set-password#token=...), so it never reaches a server log or a Referer header.
export default async function SetPasswordPage() {
  const t = await getTranslations('setPassword');
  return (
    <Card title={t('title')}>
      <SetPasswordForm />
    </Card>
  );
}
