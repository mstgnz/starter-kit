import { useTranslations } from 'next-intl';
import type { UserStatus } from '@/lib/api/types';

const STYLES: Record<UserStatus, string> = {
  invited: 'bg-amber-100 text-amber-900',
  active: 'bg-green-100 text-green-900',
  disabled: 'bg-slate-200 text-slate-700',
};

export default function StatusBadge({ status }: { status: UserStatus }) {
  const t = useTranslations('status');
  return <span className={`rounded-full px-2 py-0.5 text-xs font-medium ${STYLES[status]}`}>{t(status)}</span>;
}
