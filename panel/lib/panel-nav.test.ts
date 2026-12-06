import { readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { PERMISSIONS } from '@/lib/api/types';
import { navFor } from './panel-nav';

describe('navFor', () => {
  it('shows home and profile to every signed-in user', () => {
    expect(navFor({ permissions: [] }).map((i) => i.key)).toEqual(['home', 'profile']);
  });

  it('adds users for a caller who may read them', () => {
    expect(navFor({ permissions: [PERMISSIONS.usersRead] }).map((i) => i.key)).toEqual(['home', 'users', 'profile']);
  });

  it('does not add users for a related permission', () => {
    expect(navFor({ permissions: [PERMISSIONS.usersInvite] }).map((i) => i.key)).toEqual(['home', 'profile']);
  });
});

describe('PERMISSIONS', () => {
  // The panel names API permission keys; one the API does not define would hide a page
  // from everyone without an error.
  it('names only keys the API catalogue defines', () => {
    const source = readFileSync(path.join(import.meta.dirname, '../../api/internal/domain/permission.go'), 'utf8');
    const apiKeys = new Set([...source.matchAll(/Perm\w+\s*=\s*"([^"]+)"/g)].map((m) => m[1]));
    expect(apiKeys.size).toBeGreaterThanOrEqual(Object.keys(PERMISSIONS).length);
    for (const key of Object.values(PERMISSIONS)) {
      expect(apiKeys.has(key), key).toBe(true);
    }
  });
});
