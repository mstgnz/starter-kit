import type { NextRequest, NextResponse } from 'next/server';
import { panelConfig } from '@/lib/config';
import { readCapped } from '@/lib/http/body';
import { clientIp } from '@/lib/http/clientip';
import { sameOriginRequest } from '@/lib/http/request-guard';
import { bodyTooLarge, refused, unavailable } from './route-response';
import { upstreamJSON, UpstreamUnavailable, type UpstreamReply } from './upstream';

export type Forwarded = { reply: UpstreamReply<unknown> } | { response: NextResponse };

// forwardPost sends the body of a public auth POST (login, forgot, complete) to the API
// path, with no token. It refuses a cross-site request and a body over the cap, and
// answers 502 when the API cannot be reached; otherwise the caller gets the API's reply.
export async function forwardPost(request: NextRequest, path: string): Promise<Forwarded> {
  const cfg = panelConfig();
  if (!sameOriginRequest('POST', request.headers, cfg.origin)) return { response: refused() };
  const body = await readCapped(request);
  if (!body.ok) return { response: bodyTooLarge() };
  try {
    const reply = await upstreamJSON<unknown>({
      method: 'POST',
      path,
      body: body.body,
      clientIp: clientIp(request.headers, cfg.trustedProxyHops),
    });
    return { reply };
  } catch (err) {
    if (err instanceof UpstreamUnavailable) return { response: unavailable() };
    throw err;
  }
}
