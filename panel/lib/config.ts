// Panel configuration. It is read from the environment once per process and checked at
// start (instrumentation.ts), so a bad value stops the server before the first request.
// Nothing here reaches the browser: there are no NEXT_PUBLIC_ values.

export const APP_ENVS = ['development', 'test', 'production'] as const;
export type AppEnv = (typeof APP_ENVS)[number];

// The same bound the API puts on its TRUSTED_PROXY_HOPS.
const MAX_PROXY_HOPS = 5;

export type PanelConfig = {
  appEnv: AppEnv;
  // Base URL of the Go API, without a trailing slash: http://api:8080.
  apiUrl: string;
  // The panel's public origin, compared with the Origin header: https://panel.example.com.
  origin: string;
  // The origin is https: cookies are Secure, HSTS and upgrade-insecure-requests are sent.
  secure: boolean;
  // How many reverse proxies in front of the panel append to X-Forwarded-For.
  trustedProxyHops: number;
};

type Env = Record<string, string | undefined>;

function isAppEnv(v: string | undefined): v is AppEnv {
  return APP_ENVS.some((e) => e === v);
}

function parseHttpUrl(name: string, raw: string | undefined, errors: string[]): URL | null {
  if (!raw) {
    errors.push(`${name} is required`);
    return null;
  }
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    errors.push(`${name} is not a URL`);
    return null;
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') {
    errors.push(`${name} must be http or https`);
    return null;
  }
  if (url.username || url.password || url.search || url.hash) {
    errors.push(`${name} must not carry credentials, a query or a fragment`);
    return null;
  }
  return url;
}

// parseConfig validates env and returns the config, or throws one error naming every
// problem it found.
export function parseConfig(env: Env): PanelConfig {
  const errors: string[] = [];

  const appEnv = env.APP_ENV;
  if (!isAppEnv(appEnv)) {
    errors.push('APP_ENV must be development, test or production');
  }

  const api = parseHttpUrl('API_URL', env.API_URL, errors);
  const origin = parseHttpUrl('PANEL_ORIGIN', env.PANEL_ORIGIN, errors);
  if (origin && origin.pathname !== '/') {
    errors.push('PANEL_ORIGIN must be an origin with no path');
  }

  // Empty counts as unset, as a copied .env.example leaves it.
  const rawHops = env.TRUSTED_PROXY_HOPS || '0';
  const hops = /^\d+$/.test(rawHops) ? Number(rawHops) : NaN;
  if (!Number.isInteger(hops) || hops < 0 || hops > MAX_PROXY_HOPS) {
    errors.push(`TRUSTED_PROXY_HOPS must be between 0 and ${MAX_PROXY_HOPS}`);
  }

  if (appEnv === 'production') {
    if (origin && origin.protocol !== 'https:') {
      errors.push('PANEL_ORIGIN must be https in production');
    }
    // With no trusted hop the panel has no client address to send, and every staff member
    // would share the panel's address in the API's per-IP limits.
    if (hops === 0) {
      errors.push('TRUSTED_PROXY_HOPS must be at least 1 in production');
    }
  }

  if (errors.length > 0 || !isAppEnv(appEnv) || !api || !origin) {
    throw new Error(`panel config: ${errors.join('; ')}`);
  }
  return {
    appEnv,
    apiUrl: api.href.replace(/\/+$/, ''),
    origin: origin.origin,
    secure: origin.protocol === 'https:',
    trustedProxyHops: hops,
  };
}

let cached: PanelConfig | undefined;

// panelConfig returns the process config, reading the environment on first use.
export function panelConfig(): PanelConfig {
  cached ??= parseConfig(process.env);
  return cached;
}
