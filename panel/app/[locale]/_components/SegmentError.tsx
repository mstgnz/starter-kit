'use client';

import { useTranslations } from 'next-intl';

export type SegmentErrorProps = { error: unknown; retry: () => void };

// SegmentError is every error.tsx: a translated message, the digest that matches the
// server log, and a retry that fetches the segment again.
export default function SegmentError({ error, retry }: SegmentErrorProps) {
  const t = useTranslations('errors');
  const digest = error instanceof Error && 'digest' in error && typeof error.digest === 'string' ? error.digest : null;
  return (
    <div role="alert" className="mx-auto max-w-lg rounded-lg border border-red-200 bg-white p-6 shadow-sm">
      <h1 className="text-lg font-semibold text-red-800">{t('title')}</h1>
      <p className="mt-2 text-sm text-slate-700">{t('body')}</p>
      {digest && <p className="mt-2 font-mono text-xs text-slate-500">{t('reference', { id: digest })}</p>}
      <button
        type="button"
        onClick={() => retry()}
        className="mt-4 rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-700"
      >
        {t('retry')}
      </button>
    </div>
  );
}
