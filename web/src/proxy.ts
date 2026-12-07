import createMiddleware from 'next-intl/middleware';
import { NextRequest, NextResponse } from 'next/server';
import { routing } from './i18n/routing';
import { siteConfig } from './lib/config';
import { isPublicFile } from './lib/http/public-files';
import { contentSecurityPolicy, securityHeaders } from './lib/http/security-headers';

const intl = createMiddleware(routing);

function withHeaders(res: NextResponse, headers: Record<string, string>): NextResponse {
  for (const [name, value] of Object.entries(headers)) res.headers.set(name, value);
  return res;
}

// proxy runs before every request the matcher lets through. Pages get locale routing and a
// per-request nonce CSP; the root files in PUBLIC_FILES get the other security headers only.
export function proxy(request: NextRequest): NextResponse {
  const { secure, indexable } = siteConfig();
  const headers = securityHeaders({ secure, indexable });

  if (isPublicFile(request.nextUrl.pathname)) {
    return withHeaders(NextResponse.next(), headers);
  }

  const nonce = Buffer.from(crypto.getRandomValues(new Uint8Array(16))).toString('base64');
  const csp = contentSecurityPolicy(nonce, { dev: process.env.NODE_ENV === 'development', secure });

  // Next.js reads the nonce from the request's CSP while it renders; next-intl forwards the
  // request headers it is given.
  const forwarded = new Headers(request.headers);
  forwarded.set('x-nonce', nonce);
  forwarded.set('Content-Security-Policy', csp);

  const res = intl(new NextRequest(request, { headers: forwarded }));
  return withHeaders(res, { ...headers, 'Content-Security-Policy': csp });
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
