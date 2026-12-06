import type { Session } from '@/lib/api/types';
import { accessClaims } from './token';

// Tokens live only in these httpOnly cookies; no token reaches JavaScript
// (security-auth.md "Token storage"). The refresh cookie's path holds the refresh and
// logout routes only, so no other request carries it.
export const ACCESS_COOKIE = 'session_at';
export const REFRESH_COOKIE = 'session_rt';
export const REFRESH_COOKIE_PATH = '/api/auth/session';

// The access cookie ends this many seconds before its token does, so a page load near the
// end goes through refresh instead of an API 401.
const ACCESS_MARGIN_SECONDS = 30;

export type CookieSpec = {
  name: string;
  value: string;
  options: {
    httpOnly: true;
    sameSite: 'lax';
    secure: boolean;
    path: string;
    maxAge: number;
  };
};

function spec(name: string, value: string, path: string, maxAge: number, secure: boolean): CookieSpec {
  return { name, value, options: { httpOnly: true, sameSite: 'lax', secure, path, maxAge } };
}

// sessionCookies turns a session into its two cookies. The access lifetime is exp - iat,
// both stamped by the API, so a clock difference between panel and API cannot stretch it.
export function sessionCookies(session: Session, secure: boolean, nowMs: number): CookieSpec[] {
  const claims = accessClaims(session.access_token);
  const accessLifetime = claims
    ? claims.exp - claims.iat
    : (Date.parse(session.access_expires_at) - nowMs) / 1000;
  const accessMaxAge = Math.max(0, Math.floor(accessLifetime - ACCESS_MARGIN_SECONDS));
  const refreshMaxAge = Math.max(0, Math.floor((Date.parse(session.refresh_expires_at) - nowMs) / 1000));
  return [
    spec(ACCESS_COOKIE, session.access_token, '/', accessMaxAge, secure),
    spec(REFRESH_COOKIE, session.refresh_token, REFRESH_COOKIE_PATH, refreshMaxAge, secure),
  ];
}

// clearedCookies expires both cookies; each is cleared on the path it was set on.
export function clearedCookies(secure: boolean): CookieSpec[] {
  return [
    spec(ACCESS_COOKIE, '', '/', 0, secure),
    spec(REFRESH_COOKIE, '', REFRESH_COOKIE_PATH, 0, secure),
  ];
}

type CookieJar = { set(name: string, value: string, options: CookieSpec['options']): unknown };

export function applyCookies(jar: CookieJar, specs: CookieSpec[]): void {
  for (const s of specs) jar.set(s.name, s.value, s.options);
}
