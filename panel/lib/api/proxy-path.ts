// Characters a path segment may hold: RFC 3986 unreserved. A decoded '/', '%', '?' or
// '#' never reaches the API path.
const SEGMENT = /^[A-Za-z0-9._~-]+$/;

// upstreamPath maps the segments after /api/proxy/ to an API path. Only /v1/ paths
// outside /v1/auth/ pass: the auth routes carry tokens and have their own handlers under
// /api/auth/, which keep the tokens in cookies. Anything else is null.
export function upstreamPath(segments: readonly string[]): string | null {
  if (segments.length < 2 || segments[0] !== 'v1') return null;
  if (segments[1]?.toLowerCase() === 'auth') return null;
  for (const s of segments) {
    if (!SEGMENT.test(s) || s === '.' || s === '..') return null;
  }
  return `/${segments.join('/')}`;
}
