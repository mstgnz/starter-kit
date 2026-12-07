'use client';

import { useLocale, useTranslations } from 'next-intl';
import { Link, usePathname } from '@/i18n/navigation';
import { routing } from '@/i18n/routing';

// LocaleSwitcher links the current page in every locale. Each name is written in its own
// language, so a visitor finds theirs whatever the page's language is.
export default function LocaleSwitcher() {
  const t = useTranslations();
  const current = useLocale();
  const pathname = usePathname();
  return (
    <nav aria-label={t('nav.language')}>
      <ul className="flex gap-4 text-sm">
        {routing.locales.map((locale) => (
          <li key={locale}>
            <Link
              href={pathname}
              locale={locale}
              hrefLang={locale}
              lang={locale}
              aria-current={locale === current ? 'true' : undefined}
              className="text-slate-600 hover:text-slate-900 aria-[current=true]:font-semibold aria-[current=true]:text-slate-900"
            >
              {t(`locales.${locale}`)}
            </Link>
          </li>
        ))}
      </ul>
    </nav>
  );
}
