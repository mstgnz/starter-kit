'use client';

import SegmentError, { type SegmentErrorProps } from '@/app/[locale]/_components/SegmentError';

export default function InviteError(props: SegmentErrorProps) {
  return <SegmentError {...props} />;
}
