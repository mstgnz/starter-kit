import { localeOfPath, type Locale } from '@/i18n/routing';

const MAX_REDIRECT_LENGTH = 2048;

// sanitizeRedirect returns value when it is a same-origin path, otherwise fallback
// (security.md §1). It refuses a value that does not start with one '/', one whose second
// character is '/' or '\' (a protocol-relative URL), and any control character.
export function sanitizeRedirect(value: unknown, fallback: string): string {
  if (typeof value !== 'string' || value.length === 0 || value.length > MAX_REDIRECT_LENGTH) {
    return fallback;
  }
  if (value[0] !== '/' || value[1] === '/' || value[1] === '\\') return fallback;
  for (let i = 0; i < value.length; i++) {
    const c = value.charCodeAt(i);
    if (c < 0x20 || c === 0x7f) return fallback;
  }
  return value;
}

export function homePath(locale: Locale): string {
  return `/${locale}`;
}

// pageTarget is sanitizeRedirect for a panel page: a route handler path is never a place
// to send a person after sign-in.
export function pageTarget(value: unknown, locale: Locale): string {
  const target = sanitizeRedirect(value, homePath(locale));
  return target === '/api' || target.startsWith('/api/') || target.startsWith('/api?') ? homePath(locale) : target;
}

// loginPath is the sign-in page that returns to target afterwards. reason is a lang code
// the page shows above the form.
export function loginPath(target: string, reason?: string): string {
  const params = new URLSearchParams({ redirect: target });
  if (reason) params.set('reason', reason);
  return `/${localeOfPath(target)}/login?${params.toString()}`;
}
