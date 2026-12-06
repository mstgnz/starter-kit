import { cookies, headers } from 'next/headers';
import { redirect } from 'next/navigation';
import { localeOfPath } from '@/i18n/routing';
import { ACCESS_COOKIE } from '@/lib/auth/cookies';
import { loginPath, pageTarget } from '@/lib/auth/redirect';
import { panelConfig } from '@/lib/config';
import { clientIp } from '@/lib/http/clientip';
import { PATH_HEADER } from '@/lib/http/security-headers';
import { ApiError } from './errors';
import { fieldErrors } from './types';
import { upstreamJSON } from './upstream';

// The page being rendered, as proxy.ts recorded it, for the way back after sign-in.
async function currentPage(): Promise<string> {
  const path = (await headers()).get(PATH_HEADER) ?? '/';
  return pageTarget(path, localeOfPath(path));
}

// serverGet reads path (with its query) from the API for a Server Component, with the
// caller's access token. With no token the page goes to the refresh route, which rotates
// the session and comes back; an API 401 goes to sign-in. Any other failure throws: an
// ApiError for an API answer, UpstreamUnavailable when there was none, both caught by the
// segment's error.tsx unless the page handles them.
export async function serverGet<T>(path: string): Promise<T> {
  const token = (await cookies()).get(ACCESS_COOKIE)?.value;
  if (!token) {
    redirect(`/api/auth/session/refresh?${new URLSearchParams({ redirect: await currentPage() }).toString()}`);
  }
  const reply = await upstreamJSON<T>({
    method: 'GET',
    path,
    accessToken: token,
    clientIp: clientIp(await headers(), panelConfig().trustedProxyHops),
  });
  if (reply.status === 401) redirect(loginPath(await currentPage()));
  if (!reply.envelope.success) {
    const { lang_code, message, data } = reply.envelope;
    throw new ApiError(reply.status, lang_code, message, fieldErrors(data));
  }
  return reply.envelope.data;
}
