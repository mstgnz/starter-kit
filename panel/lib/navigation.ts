import { sanitizeRedirect } from '@/lib/auth/redirect';

// fullLoad opens path with a full page load instead of a client navigation. It is used
// whenever the session changes (sign-in, sign-out, a password set or changed): a client
// navigation keeps the router cache, which can still hold pages rendered for the old
// session, and Server Components must render again with the new cookies. It is the only
// place the panel assigns window.location, so it sanitizes here too (security.md §1): a
// path that is not same-origin opens the root instead.
export function fullLoad(path: string): void {
  window.location.assign(sanitizeRedirect(path, '/'));
}
