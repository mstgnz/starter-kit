import { isIP } from 'node:net';

// clientIp resolves the browser's address behind `hops` trusted reverse proxies with the
// API's rule (api/internal/platform/clientip): the hops-th entry from the right of
// X-Forwarded-For, then X-Real-IP. The leftmost entries are whatever the browser sent and
// are never read. With no trusted hop it returns null: Next.js keeps a browser-sent
// X-Forwarded-For and a route handler cannot read the socket address, so nothing here
// would be the client's own.
export function clientIp(headers: Headers, hops: number): string | null {
  if (hops <= 0) return null;
  const forwarded = headers.get('x-forwarded-for');
  if (forwarded !== null) {
    const entries = forwarded.split(',').map((e) => e.trim());
    const entry = entries.length >= hops ? entries[entries.length - hops] : undefined;
    if (entry !== undefined && isIP(entry) !== 0) return entry;
  }
  const real = headers.get('x-real-ip')?.trim();
  if (real && isIP(real) !== 0) return real;
  return null;
}
