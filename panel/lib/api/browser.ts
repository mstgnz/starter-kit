import { loginPath, pageTarget } from '@/lib/auth/redirect';
import { localeOfPath } from '@/i18n/routing';
import { fullLoad } from '@/lib/navigation';
import { ApiError } from './errors';
import { REFRESH_HINT_HEADER } from './session-hint';
import { fieldErrors, PANEL_CODES, parseEnvelope } from './types';

// The browser's client for Client Components. Calls go through /api/proxy, which adds the
// access token from its cookie; this code never sees a token.

export const REFRESH_URL = '/api/auth/session/refresh';

type RefreshResult = 'ok' | 'signed_out' | 'failed';

export type BrowserDeps = {
  fetch: typeof fetch;
  // Called once when the session is over; the default sends the user to sign in.
  signedOut: () => void;
};

async function unwrap<T>(res: Response): Promise<T> {
  let body: unknown = null;
  try {
    body = await res.json();
  } catch {
    // Not JSON: parseEnvelope below reports it.
  }
  const envelope = parseEnvelope<T>(body);
  if (envelope === null) {
    throw new ApiError(res.status, PANEL_CODES.unknown, 'unexpected answer');
  }
  if (!res.ok || !envelope.success) {
    throw new ApiError(res.status, envelope.lang_code, envelope.message, fieldErrors(envelope.data));
  }
  return envelope.data;
}

export function createBrowserApi(deps: BrowserDeps) {
  // One refresh in flight per page; every request that meets a 401 waits for it and
  // retries once (security-auth.md "When the client refreshes").
  let refreshing: Promise<RefreshResult> | null = null;
  let signingOut = false;

  function refresh(): Promise<RefreshResult> {
    refreshing ??= deps
      .fetch(REFRESH_URL, { method: 'POST', credentials: 'same-origin', headers: { Accept: 'application/json' } })
      .then(
        (res): RefreshResult => (res.ok ? 'ok' : res.status === 401 ? 'signed_out' : 'failed'),
        (): RefreshResult => 'failed',
      )
      .finally(() => {
        refreshing = null;
      });
    return refreshing;
  }

  function signOut(): ApiError {
    if (!signingOut) {
      signingOut = true;
      deps.signedOut();
    }
    return new ApiError(401, 'UNAUTHORIZED', 'the session has ended');
  }

  async function post(url: string, body: unknown, method = 'POST'): Promise<Response> {
    try {
      return await deps.fetch(url, {
        method,
        credentials: 'same-origin',
        headers: body === undefined ? { Accept: 'application/json' } : { Accept: 'application/json', 'Content-Type': 'application/json' },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
    } catch {
      throw new ApiError(0, PANEL_CODES.network, 'the panel cannot be reached');
    }
  }

  // call sends one API request through the proxy. A 401 refreshes the session and retries
  // once; a second 401, or a refresh the API refuses, ends the session. A refresh that
  // fails for another reason (network, rate limit) is an error, never a sign-out.
  async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
    const send = () => post(`/api/proxy${path}`, body, method);
    let res = await send();
    if (res.status === 401) {
      const refreshed = await refresh();
      if (refreshed === 'signed_out') throw signOut();
      if (refreshed === 'failed') throw new ApiError(503, PANEL_CODES.network, 'the session could not be renewed');
      res = await send();
      if (res.status === 401) throw signOut();
    } else if (res.headers.get(REFRESH_HINT_HEADER) === 'soon') {
      void refresh();
    }
    return unwrap<T>(res);
  }

  return {
    get: <T>(path: string) => call<T>('GET', path),
    post: <T>(path: string, body?: unknown) => call<T>('POST', path, body),
    put: <T>(path: string, body: unknown) => call<T>('PUT', path, body),
    patch: <T>(path: string, body: unknown) => call<T>('PATCH', path, body),
    // auth posts to a panel route under /api/auth/; there is no session to refresh there.
    auth: async <T>(path: string, body?: unknown): Promise<T> => unwrap<T>(await post(`/api/auth/${path}`, body)),
  };
}

export const api = createBrowserApi({
  fetch: (input, init) => fetch(input, init),
  signedOut: () => {
    const here = `${window.location.pathname}${window.location.search}`;
    fullLoad(loginPath(pageTarget(here, localeOfPath(here))));
  },
});
