import { describe, expect, it, vi } from 'vitest';
import { createBrowserApi, REFRESH_URL } from './browser';
import { ApiError } from './errors';

function envelope(status: number, data: unknown, langCode = status < 400 ? 'OK' : 'UNAUTHORIZED', headers: HeadersInit = {}): Response {
  return new Response(JSON.stringify({ success: status < 400, code: status, lang_code: langCode, message: 'm', data }), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  });
}

function deferred<T>() {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

// fakePanel answers like the panel routes: the proxy says 401 until a refresh succeeded.
function fakePanel(opts: { refreshStatus: number; refreshGate?: Promise<void>; afterRefresh?: number }) {
  let refreshed = false;
  const calls = { refresh: 0, proxy: 0 };
  const fetch = vi.fn(async (input: RequestInfo | URL): Promise<Response> => {
    const url = String(input);
    if (url === REFRESH_URL) {
      calls.refresh++;
      await opts.refreshGate;
      if (opts.refreshStatus === 200) refreshed = true;
      return envelope(opts.refreshStatus, null);
    }
    calls.proxy++;
    if (!refreshed) return envelope(401, null);
    return envelope(opts.afterRefresh ?? 200, { url });
  });
  return { fetch: fetch as unknown as typeof globalThis.fetch, calls };
}

describe('browser api', () => {
  it('shares one refresh among concurrent 401s and retries each request once', async () => {
    const gate = deferred<void>();
    const panel = fakePanel({ refreshStatus: 200, refreshGate: gate.promise });
    const signedOut = vi.fn();
    const api = createBrowserApi({ fetch: panel.fetch, signedOut });

    const calls = Array.from({ length: 5 }, (_, i) => api.get<{ url: string }>(`/v1/users/${i}`));
    await vi.waitFor(() => expect(panel.calls.refresh).toBe(1));
    gate.resolve();
    const results = await Promise.all(calls);

    expect(panel.calls.refresh).toBe(1);
    expect(panel.calls.proxy).toBe(10);
    expect(results.map((r) => r.url)).toEqual([0, 1, 2, 3, 4].map((i) => `/api/proxy/v1/users/${i}`));
    expect(signedOut).not.toHaveBeenCalled();
  });

  it('signs out once when the API refuses the refresh', async () => {
    const gate = deferred<void>();
    const panel = fakePanel({ refreshStatus: 401, refreshGate: gate.promise });
    const signedOut = vi.fn();
    const api = createBrowserApi({ fetch: panel.fetch, signedOut });

    const calls = Promise.allSettled([api.get('/v1/me'), api.get('/v1/users'), api.post('/v1/users', {})]);
    await vi.waitFor(() => expect(panel.calls.refresh).toBe(1));
    gate.resolve();
    const results = await calls;

    expect(panel.calls.refresh).toBe(1);
    expect(signedOut).toHaveBeenCalledTimes(1);
    for (const r of results) {
      expect(r.status).toBe('rejected');
      expect((r as PromiseRejectedResult).reason).toMatchObject({ status: 401 });
    }
  });

  it('does not sign out when the refresh fails for another reason', async () => {
    const panel = fakePanel({ refreshStatus: 502 });
    const signedOut = vi.fn();
    const api = createBrowserApi({ fetch: panel.fetch, signedOut });

    await expect(api.get('/v1/me')).rejects.toMatchObject({ status: 503, langCode: 'NETWORK' });
    expect(signedOut).not.toHaveBeenCalled();
  });

  it('signs out when the retry after a refresh is refused again', async () => {
    const panel = fakePanel({ refreshStatus: 200, afterRefresh: 401 });
    const signedOut = vi.fn();
    const api = createBrowserApi({ fetch: panel.fetch, signedOut });

    await expect(api.get('/v1/me')).rejects.toBeInstanceOf(ApiError);
    expect(panel.calls.proxy).toBe(2);
    expect(signedOut).toHaveBeenCalledTimes(1);
  });

  it('refreshes once in the background when the proxy says the token ends soon', async () => {
    const gate = deferred<void>();
    let refreshes = 0;
    const fetch = vi.fn(async (input: RequestInfo | URL): Promise<Response> => {
      if (String(input) === REFRESH_URL) {
        refreshes++;
        await gate.promise;
        return envelope(200, null);
      }
      return envelope(200, { ok: true }, 'OK', { 'x-session-refresh': 'soon' });
    });
    const api = createBrowserApi({ fetch: fetch as unknown as typeof globalThis.fetch, signedOut: vi.fn() });

    // Both calls finish while the refresh they started is still in flight.
    await Promise.all([api.get('/v1/me'), api.get('/v1/me')]);
    expect(refreshes).toBe(1);
    gate.resolve();
  });

  it('does not refresh without the hint', async () => {
    const fetch = vi.fn(async () => envelope(200, { ok: true }));
    const api = createBrowserApi({ fetch: fetch as unknown as typeof globalThis.fetch, signedOut: vi.fn() });

    await api.get('/v1/me');
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it('turns an error envelope into an ApiError with its fields', async () => {
    const fields = [{ field: 'email', lang_code: 'INVALID_EMAIL', message: 'bad' }];
    const fetch = vi.fn(async () => envelope(422, fields, 'VALIDATION_FAILED'));
    const api = createBrowserApi({ fetch: fetch as unknown as typeof globalThis.fetch, signedOut: vi.fn() });

    await expect(api.post('/v1/users', {})).rejects.toMatchObject({
      status: 422,
      langCode: 'VALIDATION_FAILED',
      fields,
    });
  });

  it('reports a body that is not an envelope as UNKNOWN', async () => {
    const fetch = vi.fn(async () => new Response('<html>bad gateway</html>', { status: 502 }));
    const api = createBrowserApi({ fetch: fetch as unknown as typeof globalThis.fetch, signedOut: vi.fn() });

    await expect(api.get('/v1/me')).rejects.toMatchObject({ status: 502, langCode: 'UNKNOWN' });
  });

  it('reports a failed fetch as NETWORK', async () => {
    const fetch = vi.fn(async () => {
      throw new TypeError('fetch failed');
    });
    const api = createBrowserApi({ fetch: fetch as unknown as typeof globalThis.fetch, signedOut: vi.fn() });

    await expect(api.auth('login', {})).rejects.toMatchObject({ status: 0, langCode: 'NETWORK' });
  });
});
