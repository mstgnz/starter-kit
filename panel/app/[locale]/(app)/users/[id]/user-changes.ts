import type { User } from '@/lib/api/types';

// The statuses an admin may set; an invited account becomes active only by setting its
// password.
const SETTABLE = ['active', 'disabled'] as const;
type SettableStatus = (typeof SETTABLE)[number];

export type UserChanges = { name?: string; status?: SettableStatus };

function settable(value: string): value is SettableStatus {
  return SETTABLE.some((s) => s === value);
}

// userChanges lists what the edit form changed, for the PATCH body. A status the browser
// left out of the form data (an invited account's disabled option gives '') or one the API
// does not accept is no change.
export function userChanges(user: Pick<User, 'name' | 'status'>, submitted: { name: string; status: string }): UserChanges {
  const changes: UserChanges = {};
  if (submitted.name !== user.name) changes.name = submitted.name;
  if (settable(submitted.status) && submitted.status !== user.status) changes.status = submitted.status;
  return changes;
}
