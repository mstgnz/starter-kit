'use client';

import SegmentError, { type SegmentErrorProps } from '@/app/[locale]/_components/SegmentError';

export default function UserError(props: SegmentErrorProps) {
  return <SegmentError {...props} />;
}
