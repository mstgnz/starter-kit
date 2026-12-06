import { panelConfig } from '@/lib/config';
import { describeError, logEvent } from '@/lib/log';
import { PANEL_CODES, parseEnvelope, type Envelope } from './types';

// Every call from the panel server to the API ends within this time.
const UPSTREAM_TIMEOUT_MS = 15_000;

export type UpstreamRequest = {
  method: string;
  // An API path such as /v1/users, built from checked segments only.
  path: string;
  // '' or a query string starting with '?'.
  search?: string;
  body?: Uint8Array<ArrayBuffer>;
  accessToken?: string;
  clientIp: string | null;
};

// callUpstream sends one request to the API. It builds every header itself, so nothing the
// browser sent is forwarded: not its cookies, not an Authorization header, not its
// X-Forwarded-For. The client address goes as one fresh X-Forwarded-For entry.
export async function callUpstream(req: UpstreamRequest): Promise<Response> {
  const headers = new Headers({ Accept: 'application/json' });
  if (req.body !== undefined) headers.set('Content-Type', 'application/json');
  if (req.accessToken) headers.set('Authorization', `Bearer ${req.accessToken}`);
  if (req.clientIp) headers.set('X-Forwarded-For', req.clientIp);
  return fetch(`${panelConfig().apiUrl}${req.path}${req.search ?? ''}`, {
    method: req.method,
    headers,
    body: req.body,
    cache: 'no-store',
    redirect: 'manual',
    signal: AbortSignal.timeout(UPSTREAM_TIMEOUT_MS),
  });
}

// UpstreamUnavailable means the API could not be reached or did not answer in time.
export class UpstreamUnavailable extends Error {
  constructor(path: string) {
    super(`api unavailable: ${path}`);
    this.name = 'UpstreamUnavailable';
  }
}

export type UpstreamReply<T> = {
  status: number;
  envelope: Envelope<T>;
  retryAfter: string | null;
};

export function panelEnvelope(status: number, langCode: string, message: string): Envelope<null> {
  return { success: false, code: status, lang_code: langCode, message, data: null };
}

// upstreamJSON calls the API and reads its envelope. An answer that is not an envelope is
// a 502 with lang code UNKNOWN; no answer at all throws UpstreamUnavailable.
export async function upstreamJSON<T>(req: UpstreamRequest): Promise<UpstreamReply<T>> {
  let res: Response;
  try {
    res = await callUpstream(req);
  } catch (err) {
    logEvent('error', 'upstream.unreachable', { method: req.method, path: req.path, error: describeError(err) });
    throw new UpstreamUnavailable(req.path);
  }
  let body: unknown = null;
  try {
    body = await res.json();
  } catch (err) {
    logEvent('error', 'upstream.body_unreadable', { path: req.path, status: res.status, error: describeError(err) });
  }
  const envelope = parseEnvelope<T>(body);
  if (envelope === null) {
    logEvent('error', 'upstream.not_an_envelope', { path: req.path, status: res.status });
    return {
      status: 502,
      envelope: panelEnvelope(502, PANEL_CODES.unknown, 'unexpected answer from the API') as Envelope<T>,
      retryAfter: null,
    };
  }
  return { status: res.status, envelope, retryAfter: res.headers.get('retry-after') };
}
