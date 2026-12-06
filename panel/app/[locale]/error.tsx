'use client';

import SegmentError, { type SegmentErrorProps } from '@/app/[locale]/_components/SegmentError';

export default function LocaleError(props: SegmentErrorProps) {
  return (
    <main className="p-6">
      <SegmentError {...props} />
    </main>
  );
}
