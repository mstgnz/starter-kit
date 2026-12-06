import { redirect } from 'next/navigation';
import { getLocale } from 'next-intl/server';
import type { Me, Permission } from '@/lib/api/types';
import { getMe } from './me';
import { can } from './permissions';

// Guards are UX: the API checks the token and the permission on every route regardless.
// Layouts do not render again on a client navigation, so every page calls its guard too.

// requireMe returns the signed-in caller. No session sends the page to refresh or sign-in
// (lib/api/server.ts); an unreachable API throws to error.tsx, never to sign-in.
export function requireMe(): Promise<Me> {
  return getMe();
}

// requirePermission returns the caller when they hold permission, or sends them to the
// forbidden page.
export async function requirePermission(permission: Permission): Promise<Me> {
  const me = await getMe();
  if (!can(me, permission)) redirect(`/${await getLocale()}/forbidden`);
  return me;
}
