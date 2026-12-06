'use client';

import SegmentError, { type SegmentErrorProps } from '@/app/[locale]/_components/SegmentError';

export default function ProfileError(props: SegmentErrorProps) {
  return <SegmentError {...props} />;
}
