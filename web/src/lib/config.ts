// Site configuration. It is read from the environment once per process and checked at
// start (instrumentation.ts), so a bad value stops the server before the first request.
// Nothing here reaches the browser: there are no NEXT_PUBLIC_ values.

export const APP_ENVS = ['development', 'test', 'production'] as const;
export type AppEnv = (typeof APP_ENVS)[number];

export type SiteConfig = {
  appEnv: AppEnv;
  // The site's public origin, with no trailing slash: https://www.example.com.
  siteUrl: string;
  // The origin is https: HSTS and upgrade-insecure-requests are sent.
  secure: boolean;
  // Search engines may index the site: production only.
  indexable: boolean;
};

type Env = Record<string, string | undefined>;

function isAppEnv(v: string | undefined): v is AppEnv {
  return APP_ENVS.some((e) => e === v);
}

function parseOrigin(name: string, raw: string | undefined, errors: string[]): URL | null {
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
  if (url.pathname !== '/') {
    errors.push(`${name} must be an origin with no path`);
    return null;
  }
  return url;
}

// parseConfig validates env and returns the config, or throws one error naming every
// problem it found.
export function parseConfig(env: Env): SiteConfig {
  const errors: string[] = [];

  const appEnv = env.APP_ENV;
  if (!isAppEnv(appEnv)) {
    errors.push('APP_ENV must be development, test or production');
  }

  const site = parseOrigin('SITE_URL', env.SITE_URL, errors);
  if (appEnv === 'production' && site && site.protocol !== 'https:') {
    errors.push('SITE_URL must be https in production');
  }

  if (errors.length > 0 || !isAppEnv(appEnv) || !site) {
    throw new Error(`site config: ${errors.join('; ')}`);
  }
  return {
    appEnv,
    siteUrl: site.origin,
    secure: site.protocol === 'https:',
    indexable: appEnv === 'production',
  };
}

let cached: SiteConfig | undefined;

// siteConfig returns the process config, reading the environment on first use.
export function siteConfig(): SiteConfig {
  cached ??= parseConfig(process.env);
  return cached;
}
