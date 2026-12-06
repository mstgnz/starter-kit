import { PERMISSIONS, type Me, type Permission } from '@/lib/api/types';
import { can } from '@/lib/auth/permissions';

export type NavItem = {
  // Key under nav in the message files.
  key: 'home' | 'users' | 'profile';
  // Path inside the locale prefix.
  href: '/' | '/users' | '/profile';
  // Shown only to a caller holding it; none means every signed-in user.
  permission?: Permission;
};

const NAV: readonly NavItem[] = [
  { key: 'home', href: '/' },
  { key: 'users', href: '/users', permission: PERMISSIONS.usersRead },
  { key: 'profile', href: '/profile' },
];

// navFor lists the sidebar entries the caller may open.
export function navFor(me: Pick<Me, 'permissions'>): NavItem[] {
  return NAV.filter((item) => item.permission === undefined || can(me, item.permission));
}
