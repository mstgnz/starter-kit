import { getTranslations } from 'next-intl/server';
import NavLink from '@/app/[locale]/_components/NavLink';
import SignOutButton from '@/app/[locale]/_components/SignOutButton';
import { requireMe } from '@/lib/auth/guards';
import { navFor } from '@/lib/panel-nav';

// The signed-in shell. Its guard sends a visitor with no session to refresh or sign-in and
// throws to error.tsx when the API cannot be reached. Each page runs its own guard too,
// because a layout does not render again on a client navigation.
export default async function AppLayout({ children }: LayoutProps<'/[locale]'>) {
  const me = await requireMe();
  const t = await getTranslations('nav');
  const tMeta = await getTranslations('meta');

  return (
    <div className="flex min-h-dvh flex-col md:flex-row">
      <aside className="flex flex-col gap-6 border-b border-slate-200 bg-white p-4 md:w-60 md:border-r md:border-b-0">
        <p className="px-3 text-sm font-semibold">{tMeta('title')}</p>
        <nav aria-label={t('label')}>
          <ul className="space-y-1">
            {navFor(me).map((item) => (
              <li key={item.key}>
                <NavLink href={item.href}>{t(item.key)}</NavLink>
              </li>
            ))}
          </ul>
        </nav>
        <div className="mt-auto space-y-2 px-3">
          <p className="truncate text-sm font-medium">{me.user.name}</p>
          <p className="truncate text-xs text-slate-500">{me.user.email}</p>
          <SignOutButton />
        </div>
      </aside>
      <main className="flex-1 p-6">{children}</main>
    </div>
  );
}
