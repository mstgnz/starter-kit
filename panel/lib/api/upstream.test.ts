import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { encodeJSON } from './json';
import { callUpstream, upstreamJSON, UpstreamUnavailable } from './upstream';

const fetchMock = vi.fn<typeof fetch>();

beforeAll(() => {
  vi.stubEnv('APP_ENV', 'test');
  vi.stubEnv('API_URL', 'http://api:8080/');
  vi.stubEnv('PANEL_ORIGIN', 'http://localhost:3000');
  vi.stubEnv('TRUSTED_PROXY_HOPS', '1');
});

beforeEach(() => {
  vi.stubGlobal('fetch', fetchMock);
  vi.spyOn(console, 'error').mockImplementation(() => {});
});

afterEach(() => {
  fetchMock.mockReset();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

function sent(): { url: string; init: RequestInit; headers: Record<string, string> } {
  const [url, init = {}] = fetchMock.mock.calls[0] ?? [];
  return { url: String(url), init, headers: Object.fromEntries(new Headers(init.headers)) };
}

describe('callUpstream', () => {
  it('builds every header itself and sends the client address as one fresh entry', async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 204 }));
    await callUpstream({
      method: 'POST',
      path: '/v1/users',
      search: '?limit=5',
      body: encodeJSON({ name: 'A' }),
      accessToken: 'access-token',
      clientIp: '203.0.113.9',
    });

    const { url, init, headers } = sent();
    expect(url).toBe('http://api:8080/v1/users?limit=5');
    expect(headers).toEqual({
      accept: 'application/json',
      'content-type': 'application/json',
      authorization: 'Bearer access-token',
      'x-forwarded-for': '203.0.113.9',
    });
    expect(init).toMatchObject({ method: 'POST', cache: 'no-store', redirect: 'manual' });
    expect(init.signal).toBeInstanceOf(AbortSignal);
  });

  it('sends no token, body type or address it was not given', async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 204 }));
    await callUpstream({ method: 'GET', path: '/v1/me', clientIp: null });

    expect(sent().headers).toEqual({ accept: 'application/json' });
  });
});

describe('upstreamJSON', () => {
  it('returns the envelope with its status and Retry-After', async () => {
    const envelope = { success: false, code: 429, lang_code: 'RATE_LIMITED', message: 'slow down', data: null };
    fetchMock.mockResolvedValue(Response.json(envelope, { status: 429, headers: { 'Retry-After': '30' } }));

    await expect(upstreamJSON({ method: 'POST', path: '/v1/auth/login', clientIp: null })).resolves.toEqual({
      status: 429,
      envelope,
      retryAfter: '30',
    });
  });

  it('turns an answer that is not an envelope into a 502 UNKNOWN', async () => {
    fetchMock.mockResolvedValue(new Response('<html>bad gateway</html>', { status: 502 }));

    const reply = await upstreamJSON({ method: 'GET', path: '/v1/me', clientIp: null });
    expect(reply.status).toBe(502);
    expect(reply.envelope.lang_code).toBe('UNKNOWN');
  });

  it('throws UpstreamUnavailable when the API cannot be reached', async () => {
    fetchMock.mockRejectedValue(new TypeError('fetch failed'));

    await expect(upstreamJSON({ method: 'GET', path: '/v1/me', clientIp: null })).rejects.toBeInstanceOf(UpstreamUnavailable);
  });
});
