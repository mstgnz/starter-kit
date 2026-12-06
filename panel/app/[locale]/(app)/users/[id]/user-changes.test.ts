import { describe, expect, it } from 'vitest';
import { userChanges } from './user-changes';

const invited = { name: 'Ada', status: 'invited' as const };
const active = { name: 'Ada', status: 'active' as const };

describe('userChanges', () => {
  // The invited option is disabled, so the browser leaves status out of the form data.
  it('sends no status for an invited user whose status field was left out', () => {
    expect(userChanges(invited, { name: 'Ada', status: '' })).toEqual({});
  });

  it('sends only the name when an invited user is renamed', () => {
    expect(userChanges(invited, { name: 'Ada Lovelace', status: '' })).toEqual({ name: 'Ada Lovelace' });
  });

  it('sends nothing when nothing changed', () => {
    expect(userChanges(active, { name: 'Ada', status: 'active' })).toEqual({});
  });

  it('sends a move between active and disabled', () => {
    expect(userChanges(active, { name: 'Ada', status: 'disabled' })).toEqual({ status: 'disabled' });
    expect(userChanges({ name: 'Ada', status: 'disabled' }, { name: 'Ada', status: 'active' })).toEqual({ status: 'active' });
  });

  it('never sends a status the API does not accept', () => {
    expect(userChanges(active, { name: 'Ada', status: 'invited' })).toEqual({});
    expect(userChanges(active, { name: 'Ada', status: 'root' })).toEqual({});
  });
});
