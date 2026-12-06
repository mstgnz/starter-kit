import type { Metadata } from 'next';
import { getTranslations } from 'next-intl/server';
import { Card } from '@/app/[locale]/_components/ui';
import { Link } from '@/i18n/navigation';
import ForgotForm from './ForgotForm';

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations('forgot');
  return { title: t('title') };
}

export default async function ForgotPasswordPage() {
  const t = await getTranslations('forgot');
  return (
    <Card title={t('title')}>
      <div className="space-y-4">
        <ForgotForm />
        <Link href="/login" className="block text-sm underline">
          {t('back')}
        </Link>
      </div>
    </Card>
  );
}
