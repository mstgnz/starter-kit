'use client';

import { usePathname } from 'next/navigation';
import { localeOfPath } from '@/i18n/routing';
import en from '@/messages/en.json';
import tr from '@/messages/tr.json';
import './globals.css';

const ERRORS = { en: en.errors, tr: tr.errors } as const;

// Replaces the root layout when the layout itself fails, so it has no intl provider and
// picks its words from the path's locale.
export default function GlobalError({ error, retry }: { error: unknown; retry: () => void }) {
  const locale = localeOfPath(usePathname() ?? '/');
  const t = ERRORS[locale];
  const digest = error instanceof Error && 'digest' in error && typeof error.digest === 'string' ? error.digest : null;
  return (
    <html lang={locale}>
      <body className="min-h-dvh p-6">
        <main role="alert" className="mx-auto max-w-lg rounded-lg border border-red-200 bg-white p-6 shadow-sm">
          <h1 className="text-lg font-semibold text-red-800">{t.title}</h1>
          <p className="mt-2 text-sm text-slate-700">{t.body}</p>
          {digest && <p className="mt-2 font-mono text-xs text-slate-500">{t.reference.replace('{id}', digest)}</p>}
          <button
            type="button"
            onClick={() => retry()}
            className="mt-4 rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-700"
          >
            {t.retry}
          </button>
        </main>
      </body>
    </html>
  );
}
