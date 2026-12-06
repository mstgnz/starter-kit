'use client';

import SegmentError, { type SegmentErrorProps } from '@/app/[locale]/_components/SegmentError';

export default function AppError(props: SegmentErrorProps) {
  return <SegmentError {...props} />;
}
