'use client';

import SegmentError, { type SegmentErrorProps } from '@/app/[locale]/_components/SegmentError';

export default function AuthError(props: SegmentErrorProps) {
  return <SegmentError {...props} />;
}
