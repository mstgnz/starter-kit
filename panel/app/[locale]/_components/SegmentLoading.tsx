import { getTranslations } from 'next-intl/server';

// SegmentLoading is every loading.tsx: shown while a segment's data arrives.
export default async function SegmentLoading() {
  const t = await getTranslations('common');
  return (
    <p role="status" aria-live="polite" className="p-6 text-sm text-slate-500">
      {t('loading')}
    </p>
  );
}
