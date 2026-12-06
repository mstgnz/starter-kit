import { describe, expect, it } from 'vitest';
import { loginPath, pageTarget, sanitizeRedirect } from './redirect';

describe('sanitizeRedirect', () => {
  const fallback = '/en';

  it.each([
    ['/en/users', '/en/users'],
    ['/en/users?after=abc', '/en/users?after=abc'],
    ['/', '/'],
    ['/en/a\\b', '/en/a\\b'],
  ])('keeps the same-origin path %s', (value, want) => {
    expect(sanitizeRedirect(value, fallback)).toBe(want);
  });

  it.each([
    ['protocol-relative', '//evil.example'],
    ['backslash protocol-relative', '/\\evil.example'],
    ['absolute URL', 'https://evil.example/'],
    ['scheme', 'javascript:alert(1)'],
    ['no leading slash', 'en/users'],
    ['empty', ''],
    ['tab', '/en\t/users'],
    ['newline', '/en\n//evil.example'],
    ['NUL', '/en\u0000'],
    ['DEL', '/en\u007f'],
    ['too long', `/${'a'.repeat(2048)}`],
  ])('refuses %s', (_, value) => {
    expect(sanitizeRedirect(value, fallback)).toBe(fallback);
  });

  it.each([[undefined], [null], [42], [['/en']]])('refuses the non-string %s', (value) => {
    expect(sanitizeRedirect(value, fallback)).toBe(fallback);
  });
});

describe('pageTarget', () => {
  it('sends a route handler path home', () => {
    expect(pageTarget('/api/auth/session/logout', 'tr')).toBe('/tr');
    expect(pageTarget('/api', 'en')).toBe('/en');
    expect(pageTarget('/api?x=1', 'en')).toBe('/en');
  });

  it('keeps a page path, including one that starts with api in its name', () => {
    expect(pageTarget('/en/users/1', 'en')).toBe('/en/users/1');
    expect(pageTarget('/apis', 'en')).toBe('/apis');
  });
});

describe('loginPath', () => {
  it('uses the locale of the target and encodes it', () => {
    expect(loginPath('/tr/users?after=x')).toBe('/tr/login?redirect=%2Ftr%2Fusers%3Fafter%3Dx');
  });

  it('falls back to the default locale and carries a reason', () => {
    expect(loginPath('/', 'NETWORK')).toBe('/en/login?redirect=%2F&reason=NETWORK');
  });
});
