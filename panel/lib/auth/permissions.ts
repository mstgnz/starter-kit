import type { Me, Permission } from '@/lib/api/types';

// can reports whether the caller holds permission. The API decides what a superuser holds
// (every catalogue key) and checks every route again; this only shapes what the panel
// shows.
export function can(me: Pick<Me, 'permissions'>, permission: Permission): boolean {
  return me.permissions.includes(permission);
}
