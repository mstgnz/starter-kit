import { NextResponse, type NextRequest } from 'next/server';
import { localeOfPath } from '@/i18n/routing';
import { ok, refused, relay, unauthenticated, unavailable } from '@/lib/api/route-response';
import { UpstreamUnavailable } from '@/lib/api/upstream';
import { applyCookies, REFRESH_COOKIE, sessionCookies } from '@/lib/auth/cookies';
import { loginPath, pageTarget } from '@/lib/auth/redirect';
import { refreshSession, type RefreshOutcome } from '@/lib/auth/refresh';
import { panelConfig } from '@/lib/config';
import { clientIp } from '@/lib/http/clientip';
import { sameOriginRequest } from '@/lib/http/request-guard';

// A refused rotation leaves the cookies in place: a concurrent request may have just set
// fresh ones, and clearing here would erase them. A dead refresh token is harmless; the
// next sign-in replaces it.

async function rotate(request: NextRequest, refreshToken: string): Promise<RefreshOutcome | null> {
  try {
    return await refreshSession(refreshToken, clientIp(request.headers, panelConfig().trustedProxyHops));
  } catch (err) {
    if (err instanceof UpstreamUnavailable) return null;
    throw err;
  }
}

// POST is the browser's refresh (lib/api/browser.ts): 200 with new cookies, or the API's
// refusal.
export async function POST(request: NextRequest) {
  const cfg = panelConfig();
  if (!sameOriginRequest('POST', request.headers, cfg.origin)) return refused();
  const token = request.cookies.get(REFRESH_COOKIE)?.value;
  if (!token) return unauthenticated();

  const outcome = await rotate(request, token);
  if (outcome === null) return unavailable();
  if (!outcome.ok) return relay(outcome.reply);
  const res = ok(200, null);
  applyCookies(res.cookies, sessionCookies(outcome.session, cfg.secure, Date.now()));
  return res;
}

// GET ?redirect=<page> is the page-load refresh: a Server Component found no access cookie
// and sent the browser here. It rotates and answers 303 back to the page, or to sign-in.
// Any Sec-Fetch-Site is accepted, because a link from mail or chat arrives cross-site; a
// forged visit can only renew the victim's own session and land on a same-origin page.
export async function GET(request: NextRequest) {
  const cfg = panelConfig();
  const raw = request.nextUrl.searchParams.get('redirect');
  const target = pageTarget(raw, localeOfPath(raw ?? '/'));
  const seeOther = (path: string) => NextResponse.redirect(new URL(path, cfg.origin), 303);

  const token = request.cookies.get(REFRESH_COOKIE)?.value;
  if (!token) return seeOther(loginPath(target));

  const outcome = await rotate(request, token);
  if (outcome === null) return seeOther(loginPath(target, 'NETWORK'));
  if (!outcome.ok) {
    const status = outcome.reply.status;
    const reason = status === 429 ? 'RATE_LIMITED' : status >= 500 ? 'NETWORK' : undefined;
    return seeOther(loginPath(target, reason));
  }
  const res = seeOther(target);
  applyCookies(res.cookies, sessionCookies(outcome.session, cfg.secure, Date.now()));
  return res;
}
