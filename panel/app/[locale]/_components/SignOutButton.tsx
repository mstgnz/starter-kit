'use client';

import { useLocale, useTranslations } from 'next-intl';
import { useState } from 'react';
import { api } from '@/lib/api/browser';
import { fullLoad } from '@/lib/navigation';

// Ends the session at the API and clears the cookies, then opens sign-in. The cookies are
// cleared even when the API call fails, so the browser is signed out either way.
export default function SignOutButton() {
  const t = useTranslations('nav');
  const locale = useLocale();
  const [pending, setPending] = useState(false);

  async function signOut() {
    setPending(true);
    try {
      await api.auth('session/logout');
    } catch {
      // The route has cleared the cookies; sign-in is the right place either way.
    }
    fullLoad(`/${locale}/login`);
  }

  return (
    <button
      type="button"
      onClick={signOut}
      disabled={pending}
      className="w-full rounded-md border border-slate-300 px-3 py-2 text-left text-sm hover:bg-slate-100 disabled:opacity-60"
    >
      {pending ? t('signingOut') : t('signOut')}
    </button>
  );
}
