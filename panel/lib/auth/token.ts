// accessClaims reads iat and exp from an access token without verifying it. The panel
// uses them only to time its cookie and its refresh hint; the API verifies every token
// it receives.
export function accessClaims(token: string): { iat: number; exp: number } | null {
  const payload = token.split('.')[1];
  if (payload === undefined) return null;
  try {
    const claims: unknown = JSON.parse(Buffer.from(payload, 'base64url').toString('utf8'));
    if (typeof claims !== 'object' || claims === null) return null;
    const { iat, exp } = claims as { iat?: unknown; exp?: unknown };
    if (typeof iat !== 'number' || typeof exp !== 'number' || exp <= iat) return null;
    return { iat, exp };
  } catch {
    return null;
  }
}

// Under this many seconds left, a proxied response asks the browser to refresh before the
// token expires (docs/project/flows/refresh.md step 1).
export const REFRESH_SOON_SECONDS = 60;

export function expiresSoon(token: string, nowMs: number): boolean {
  const claims = accessClaims(token);
  return claims !== null && claims.exp - nowMs / 1000 < REFRESH_SOON_SECONDS;
}
