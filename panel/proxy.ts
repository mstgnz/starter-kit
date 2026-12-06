import createMiddleware from 'next-intl/middleware';
import { NextRequest, NextResponse } from 'next/server';
import { routing } from './i18n/routing';
import { panelConfig } from './lib/config';
import { contentSecurityPolicy, PATH_HEADER, securityHeaders } from './lib/http/security-headers';

const intl = createMiddleware(routing);

function withHeaders(res: NextResponse, headers: Record<string, string>): NextResponse {
  for (const [name, value] of Object.entries(headers)) res.headers.set(name, value);
  return res;
}

// proxy runs before every request the matcher lets through. Pages get locale routing and a
// per-request nonce CSP; route handlers and files get the other security headers only.
export function proxy(request: NextRequest): NextResponse {
  const { secure } = panelConfig();
  const { pathname, search } = request.nextUrl;

  if (pathname === '/api' || pathname.startsWith('/api/')) {
    return withHeaders(NextResponse.next(), { ...securityHeaders(secure), 'Cache-Control': 'no-store' });
  }
  // A file such as /robots.txt: no locale, no HTML.
  if (/\.[^/]+$/.test(pathname)) {
    return withHeaders(NextResponse.next(), securityHeaders(secure));
  }

  const nonce = Buffer.from(crypto.getRandomValues(new Uint8Array(16))).toString('base64');
  const csp = contentSecurityPolicy(nonce, { dev: process.env.NODE_ENV === 'development', secure });

  // Next.js reads the nonce from the request's CSP while it renders; next-intl forwards the
  // request headers it is given. PATH_HEADER is set here, so a value the browser sent is
  // replaced.
  const headers = new Headers(request.headers);
  headers.set('x-nonce', nonce);
  headers.set('Content-Security-Policy', csp);
  headers.set(PATH_HEADER, `${pathname}${search}`);

  const res = intl(new NextRequest(request, { headers }));
  return withHeaders(res, { ...securityHeaders(secure), 'Content-Security-Policy': csp });
}

export const config = {
  matcher: [
    {
      source: '/((?!_next/static|_next/image|favicon.ico).*)',
      missing: [
        { type: 'header', key: 'next-router-prefetch' },
        { type: 'header', key: 'purpose', value: 'prefetch' },
      ],
    },
  ],
};
