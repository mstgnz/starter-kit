import type { Metadata } from 'next';
import { getTranslations } from 'next-intl/server';
import { Card, Notice } from '@/app/[locale]/_components/ui';
import { first } from '@/app/[locale]/_components/search-params';
import { Link } from '@/i18n/navigation';
import { localeOfPath } from '@/i18n/routing';
import { pageTarget } from '@/lib/auth/redirect';
import LoginForm from './LoginForm';

// Why the user was sent here, shown above the form. Other values are ignored.
const REASONS = ['NETWORK', 'RATE_LIMITED', 'UNAUTHORIZED'] as const;
const NOTICES = ['passwordSet', 'passwordChanged'] as const;

function oneOf<T extends string>(list: readonly T[], value: string | undefined): T | undefined {
  return list.find((v) => v === value);
}

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations('login');
  return { title: t('title') };
}

export default async function LoginPage({ params, searchParams }: PageProps<'/[locale]/login'>) {
  const { locale } = await params;
  const query = await searchParams;
  const t = await getTranslations('login');
  const tApi = await getTranslations('apiErrors');

  const target = pageTarget(first(query.redirect), localeOfPath(`/${locale}`));
  const reason = oneOf(REASONS, first(query.reason));
  const notice = oneOf(NOTICES, first(query.notice));

  return (
    <Card title={t('title')}>
      <div className="space-y-4">
        {reason && <Notice tone="error">{tApi(reason)}</Notice>}
        {notice && <Notice tone="success">{t(notice)}</Notice>}
        <LoginForm target={target} />
        <Link href="/forgot-password" className="block text-sm underline">
          {t('forgot')}
        </Link>
      </div>
    </Card>
  );
}
