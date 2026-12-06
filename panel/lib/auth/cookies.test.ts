import { describe, expect, it } from 'vitest';
import type { Session } from '@/lib/api/types';
import { ACCESS_COOKIE, applyCookies, clearedCookies, REFRESH_COOKIE, REFRESH_COOKIE_PATH, sessionCookies } from './cookies';
import { accessClaims, expiresSoon } from './token';

const NOW = Date.parse('2026-12-06T10:00:00Z');

function jwt(claims: Record<string, unknown>): string {
  const part = (v: unknown) => Buffer.from(JSON.stringify(v)).toString('base64url');
  return `${part({ alg: 'HS256', typ: 'JWT' })}.${part(claims)}.signature`;
}

function session(accessToken: string, refreshExpiresAt = '2027-01-05T10:00:00Z'): Session {
  return {
    access_token: accessToken,
    access_expires_at: '2026-12-06T10:15:00Z',
    refresh_token: 'opaque-refresh',
    refresh_expires_at: refreshExpiresAt,
    user: {
      id: 'u1',
      email: 'a@example.com',
      name: 'A',
      status: 'active',
      is_superuser: false,
      email_verified_at: null,
      created_at: '2026-12-01T00:00:00Z',
      updated_at: '2026-12-01T00:00:00Z',
    },
  };
}

describe('sessionCookies', () => {
  const iat = NOW / 1000;
  const token = jwt({ sub: 'u1', iat, exp: iat + 900 });

  it('sets both cookies httpOnly, SameSite=Lax, on their own paths', () => {
    const [access, refresh] = sessionCookies(session(token), true, NOW);
    expect(access).toEqual({
      name: ACCESS_COOKIE,
      value: token,
      options: { httpOnly: true, sameSite: 'lax', secure: true, path: '/', maxAge: 870 },
    });
    expect(refresh).toEqual({
      name: REFRESH_COOKIE,
      value: 'opaque-refresh',
      options: { httpOnly: true, sameSite: 'lax', secure: true, path: REFRESH_COOKIE_PATH, maxAge: 30 * 24 * 3600 },
    });
  });

  it('times the access cookie from the token, not from the panel clock', () => {
    const [access] = sessionCookies(session(token), false, NOW + 600_000);
    expect(access?.options.maxAge).toBe(870);
    expect(access?.options.secure).toBe(false);
  });

  it('falls back to access_expires_at when the token cannot be read', () => {
    const [access] = sessionCookies(session('not-a-jwt'), true, NOW);
    expect(access?.options.maxAge).toBe(870);
  });

  it('never gives a negative max age', () => {
    const [access, refresh] = sessionCookies(session(jwt({ iat, exp: iat + 10 }), '2026-12-01T00:00:00Z'), true, NOW);
    expect(access?.options.maxAge).toBe(0);
    expect(refresh?.options.maxAge).toBe(0);
  });
});

describe('clearedCookies', () => {
  it('expires each cookie on the path it was set on', () => {
    expect(clearedCookies(true).map((c) => [c.name, c.value, c.options.path, c.options.maxAge])).toEqual([
      [ACCESS_COOKIE, '', '/', 0],
      [REFRESH_COOKIE, '', REFRESH_COOKIE_PATH, 0],
    ]);
  });

  it('applies every spec to the jar', () => {
    const set: string[] = [];
    applyCookies({ set: (name) => set.push(name) }, clearedCookies(false));
    expect(set).toEqual([ACCESS_COOKIE, REFRESH_COOKIE]);
  });
});

describe('accessClaims', () => {
  it.each([
    ['no payload', 'abc'],
    ['a payload that is not JSON', 'a.b.c'],
    ['a payload that is not an object', `x.${Buffer.from('42').toString('base64url')}.y`],
    ['a missing exp', jwt({ iat: 1 })],
    ['a string iat', jwt({ iat: '1', exp: 2 })],
    ['exp not after iat', jwt({ iat: 5, exp: 5 })],
  ])('refuses %s', (_, token) => {
    expect(accessClaims(token)).toBeNull();
  });
});

describe('expiresSoon', () => {
  const iat = NOW / 1000;

  it('is true under 60 seconds left', () => {
    expect(expiresSoon(jwt({ iat, exp: iat + 59 }), NOW)).toBe(true);
  });

  it('is false at 60 seconds or more', () => {
    expect(expiresSoon(jwt({ iat, exp: iat + 60 }), NOW)).toBe(false);
  });

  it('is false for a token it cannot read', () => {
    expect(expiresSoon('garbage', NOW)).toBe(false);
  });
});
