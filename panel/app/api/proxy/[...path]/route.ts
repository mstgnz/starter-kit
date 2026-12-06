import { NextResponse, type NextRequest } from 'next/server';
import { upstreamPath } from '@/lib/api/proxy-path';
import { bodyTooLarge, notFound, refused, unauthenticated, unavailable } from '@/lib/api/route-response';
import { REFRESH_HINT_HEADER } from '@/lib/api/session-hint';
import { callUpstream, type UpstreamRequest } from '@/lib/api/upstream';
import { ACCESS_COOKIE } from '@/lib/auth/cookies';
import { expiresSoon } from '@/lib/auth/token';
import { panelConfig } from '@/lib/config';
import { readCapped } from '@/lib/http/body';
import { clientIp } from '@/lib/http/clientip';
import { describeError, logEvent } from '@/lib/log';
import { sameOriginRequest } from '@/lib/http/request-guard';

const WITH_BODY = new Set(['POST', 'PUT', 'PATCH']);

// /api/proxy/v1/... is the browser's only way to the API. It adds the access token from
// its cookie as a Bearer header and passes the API's answer through. A missing cookie is
// a 401 without an API call, so the browser refreshes and retries.
async function handle(request: NextRequest, ctx: RouteContext<'/api/proxy/[...path]'>): Promise<NextResponse> {
  const cfg = panelConfig();
  if (!sameOriginRequest(request.method, request.headers, cfg.origin)) return refused();

  const path = upstreamPath((await ctx.params).path);
  if (path === null) return notFound();

  const token = request.cookies.get(ACCESS_COOKIE)?.value;
  if (!token) return unauthenticated();

  const upstream: UpstreamRequest = {
    method: request.method,
    path,
    search: request.nextUrl.search,
    accessToken: token,
    clientIp: clientIp(request.headers, cfg.trustedProxyHops),
  };
  if (WITH_BODY.has(request.method)) {
    const body = await readCapped(request);
    if (!body.ok) return bodyTooLarge();
    upstream.body = body.body;
  }

  let res: Response;
  try {
    res = await callUpstream(upstream);
  } catch (err) {
    logEvent('error', 'proxy.upstream_unreachable', { method: request.method, path, error: describeError(err) });
    return unavailable();
  }

  const out = new NextResponse(res.body, { status: res.status });
  out.headers.set('Content-Type', res.headers.get('content-type') ?? 'application/json');
  out.headers.set('Cache-Control', 'no-store');
  const retryAfter = res.headers.get('retry-after');
  if (retryAfter) out.headers.set('Retry-After', retryAfter);
  if (expiresSoon(token, Date.now())) out.headers.set(REFRESH_HINT_HEADER, 'soon');
  return out;
}

export const GET = handle;
export const POST = handle;
export const PUT = handle;
export const PATCH = handle;
export const DELETE = handle;
