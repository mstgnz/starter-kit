import { NextResponse } from 'next/server';
import { PANEL_CODES, type Envelope } from './types';
import { panelEnvelope, type UpstreamReply } from './upstream';

// Route handlers answer the browser in the API's envelope, so lib/api/browser.ts reads
// every answer the same way.

export function envelopeResponse<T>(status: number, envelope: Envelope<T>, retryAfter?: string | null): NextResponse {
  const res = NextResponse.json(envelope, { status });
  res.headers.set('Cache-Control', 'no-store');
  if (retryAfter) res.headers.set('Retry-After', retryAfter);
  return res;
}

// relay passes an API answer on: its status, its envelope, its Retry-After.
export function relay<T>(reply: UpstreamReply<T>): NextResponse {
  return envelopeResponse(reply.status, reply.envelope, reply.retryAfter);
}

export function ok<T>(status: number, data: T): NextResponse {
  return envelopeResponse(status, { success: true, code: status, lang_code: 'OK', message: 'ok', data });
}

export function unavailable(): NextResponse {
  return envelopeResponse(502, panelEnvelope(502, PANEL_CODES.network, 'the API cannot be reached'));
}

export function refused(): NextResponse {
  return envelopeResponse(403, panelEnvelope(403, 'FORBIDDEN', 'cross-site request refused'));
}

export function unauthenticated(): NextResponse {
  return envelopeResponse(401, panelEnvelope(401, 'UNAUTHORIZED', 'authentication required'));
}

export function bodyTooLarge(): NextResponse {
  return envelopeResponse(413, panelEnvelope(413, 'BODY_TOO_LARGE', 'request body too large'));
}

export function notFound(): NextResponse {
  return envelopeResponse(404, panelEnvelope(404, 'NOT_FOUND', 'not found'));
}

export function unexpectedAnswer(): NextResponse {
  return envelopeResponse(502, panelEnvelope(502, PANEL_CODES.unknown, 'unexpected answer from the API'));
}
