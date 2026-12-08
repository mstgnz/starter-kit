import { createHash } from 'node:crypto';
import { encodeJSON } from '@/lib/api/json';
import { PANEL_CODES, parseSession, type Session } from '@/lib/api/types';
import { panelEnvelope, upstreamJSON, type UpstreamReply } from '@/lib/api/upstream';
import { logEvent } from '@/lib/log';

export type RefreshOutcome = { ok: true; session: Session } | { ok: false; reply: UpstreamReply<unknown> };

export type Rotate = (refreshToken: string, clientIp: string | null) => Promise<RefreshOutcome>;

// singleFlight shares one rotation among the concurrent callers that hold the same
// refresh token: a second tab or page load waits for the first and gets the same pair,
// instead of presenting a token the API is rotating (docs/project/flows/refresh.md step 4).
// An entry lives only while its call is in flight, so a later caller with the old token
// gets the API's answer, never a kept pair. The map is touched only on the event loop;
// across panel processes the API's 30 s reuse window answers (M-AUTH-04).
export function singleFlight(rotate: Rotate): Rotate {
  const inFlight = new Map<string, Promise<RefreshOutcome>>();
  return (refreshToken, clientIp) => {
    const key = createHash('sha256').update(refreshToken).digest('base64url');
    const pending = inFlight.get(key);
    if (pending) return pending;
    const call = rotate(refreshToken, clientIp).finally(() => inFlight.delete(key));
    inFlight.set(key, call);
    return call;
  };
}

async function rotateAtApi(refreshToken: string, clientIp: string | null): Promise<RefreshOutcome> {
  const reply = await upstreamJSON<unknown>({
    method: 'POST',
    path: '/v1/auth/refresh',
    body: encodeJSON({ refresh_token: refreshToken }),
    clientIp,
  });
  if (reply.status !== 200 || !reply.envelope.success) return { ok: false, reply };
  const session = parseSession(reply.envelope.data);
  if (session === null) {
    logEvent('error', 'auth.refresh.not_a_session', { status: reply.status });
    return {
      ok: false,
      reply: { status: 502, envelope: panelEnvelope(502, PANEL_CODES.unknown, 'unexpected answer from the API'), retryAfter: null },
    };
  }
  return { ok: true, session };
}

// refreshSession rotates a refresh token at the API, one call per token at a time.
export const refreshSession = singleFlight(rotateAtApi);
