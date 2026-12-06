import type { NextRequest } from 'next/server';
import { forwardPost } from '@/lib/api/forward';
import { ok, relay, unexpectedAnswer } from '@/lib/api/route-response';
import { parseSession } from '@/lib/api/types';
import { applyCookies, sessionCookies } from '@/lib/auth/cookies';
import { panelConfig } from '@/lib/config';

// POST /api/auth/login exchanges {email, password} for a session. The tokens go into
// httpOnly cookies; the browser gets the user only.
export async function POST(request: NextRequest) {
  const forwarded = await forwardPost(request, '/v1/auth/login');
  if ('response' in forwarded) return forwarded.response;
  const { reply } = forwarded;
  if (reply.status !== 200 || !reply.envelope.success) return relay(reply);

  const session = parseSession(reply.envelope.data);
  if (session === null) return unexpectedAnswer();
  const res = ok(200, { user: session.user });
  applyCookies(res.cookies, sessionCookies(session, panelConfig().secure, Date.now()));
  return res;
}
