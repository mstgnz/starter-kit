import type { NextRequest, NextResponse } from 'next/server';
import { encodeJSON } from '@/lib/api/json';
import { ok, refused, relay, unavailable } from '@/lib/api/route-response';
import { upstreamJSON, UpstreamUnavailable } from '@/lib/api/upstream';
import { applyCookies, clearedCookies, REFRESH_COOKIE } from '@/lib/auth/cookies';
import { panelConfig } from '@/lib/config';
import { clientIp } from '@/lib/http/clientip';
import { sameOriginRequest } from '@/lib/http/request-guard';

// POST /api/auth/session/logout ends the session's family at the API, then clears both
// cookies. The cookies are cleared even when the API cannot be reached, and the answer
// says so, so the page can tell the user the server-side end did not happen.
export async function POST(request: NextRequest) {
  const cfg = panelConfig();
  if (!sameOriginRequest('POST', request.headers, cfg.origin)) return refused();

  let res: NextResponse = ok(200, null);
  const token = request.cookies.get(REFRESH_COOKIE)?.value;
  if (token) {
    try {
      const reply = await upstreamJSON<unknown>({
        method: 'POST',
        path: '/v1/auth/logout',
        body: encodeJSON({ refresh_token: token }),
        clientIp: clientIp(request.headers, cfg.trustedProxyHops),
      });
      if (!reply.envelope.success) res = relay(reply);
    } catch (err) {
      if (!(err instanceof UpstreamUnavailable)) throw err;
      res = unavailable();
    }
  }
  applyCookies(res.cookies, clearedCookies(cfg.secure));
  return res;
}
