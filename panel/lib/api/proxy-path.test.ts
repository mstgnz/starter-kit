import { describe, expect, it } from 'vitest';
import { upstreamPath } from './proxy-path';

describe('upstreamPath', () => {
  it.each([
    [['v1', 'me'], '/v1/me'],
    [['v1', 'users', '0193b7a2-7c1e-7d3a-9a55-1f2e3d4c5b6a', 'roles'], '/v1/users/0193b7a2-7c1e-7d3a-9a55-1f2e3d4c5b6a/roles'],
    [['v1', 'me', 'password'], '/v1/me/password'],
    [['v1', 'a.b_c~d-e'], '/v1/a.b_c~d-e'],
  ])('passes %j', (segments, want) => {
    expect(upstreamPath(segments)).toBe(want);
  });

  it.each([
    ['nothing', []],
    ['the version alone', ['v1']],
    ['another version', ['v2', 'users']],
    ['an unversioned path', ['healthz', 'x']],
    ['the auth routes', ['v1', 'auth', 'refresh']],
    ['the auth routes in another case', ['v1', 'AUTH', 'login']],
    ['a dot segment', ['v1', '.', 'me']],
    ['a parent segment', ['v1', 'users', '..', 'auth', 'refresh']],
    ['a decoded slash', ['v1', 'users/1']],
    ['a percent sign', ['v1', 'users%2F1']],
    ['a query', ['v1', 'users?limit=1']],
    ['a fragment', ['v1', 'users#x']],
    ['a backslash', ['v1', 'users\\1']],
    ['an empty segment', ['v1', 'users', '']],
    ['a space', ['v1', 'us ers']],
    ['a non-ASCII letter', ['v1', 'üsers']],
  ])('refuses %s', (_, segments) => {
    expect(upstreamPath(segments)).toBeNull();
  });
});
