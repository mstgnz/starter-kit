// Headers proxy.ts puts on every response it handles (R-SECURITY-09, R-SECURITY-10,
// R-SECURITY-11). HSTS carries no preload: the kit cannot know that every subdomain of a
// project's domain serves HTTPS, and a preload entry is hard to take back.

// The request header proxy.ts sets to the page's path and query, so a server guard can
// send the user back there after sign-in. Its value is sanitized before any redirect.
export const PATH_HEADER = 'x-panel-path';

export function securityHeaders(secure: boolean): Record<string, string> {
  const headers: Record<string, string> = {
    'X-Content-Type-Options': 'nosniff',
    'X-Frame-Options': 'DENY',
    'Referrer-Policy': 'no-referrer',
    'X-Robots-Tag': 'noindex, nofollow',
    'Cross-Origin-Opener-Policy': 'same-origin',
    'Permissions-Policy': 'camera=(), microphone=(), geolocation=(), payment=()',
  };
  if (secure) {
    headers['Strict-Transport-Security'] = 'max-age=31536000; includeSubDomains';
  }
  return headers;
}

// contentSecurityPolicy follows the Next.js 16.5 nonce guide: scripts run only with the
// request's nonce, never inline. Development adds what React's dev tooling needs.
export function contentSecurityPolicy(nonce: string, opts: { dev: boolean; secure: boolean }): string {
  const directives = [
    "default-src 'self'",
    `script-src 'self' 'nonce-${nonce}' 'strict-dynamic'${opts.dev ? " 'unsafe-eval'" : ''}`,
    `style-src 'self' ${opts.dev ? "'unsafe-inline'" : `'nonce-${nonce}'`}`,
    "img-src 'self' blob: data:",
    "font-src 'self'",
    "connect-src 'self'",
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'self'",
    "frame-ancestors 'none'",
  ];
  if (opts.secure) directives.push('upgrade-insecure-requests');
  return directives.join('; ');
}
