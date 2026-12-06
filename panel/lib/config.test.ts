import { describe, expect, it } from 'vitest';
import { parseConfig } from './config';

const DEV = {
  APP_ENV: 'development',
  API_URL: 'http://localhost:8080',
  PANEL_ORIGIN: 'http://localhost:3000',
};

const PROD = {
  APP_ENV: 'production',
  API_URL: 'http://api:8080/',
  PANEL_ORIGIN: 'https://panel.example.com',
  TRUSTED_PROXY_HOPS: '1',
};

describe('parseConfig', () => {
  it('reads a development config with no trusted hop', () => {
    expect(parseConfig(DEV)).toEqual({
      appEnv: 'development',
      apiUrl: 'http://localhost:8080',
      origin: 'http://localhost:3000',
      secure: false,
      trustedProxyHops: 0,
    });
  });

  it('reads a production config and trims the API URL', () => {
    expect(parseConfig(PROD)).toEqual({
      appEnv: 'production',
      apiUrl: 'http://api:8080',
      origin: 'https://panel.example.com',
      secure: true,
      trustedProxyHops: 1,
    });
  });

  it('reads an empty hop count as none', () => {
    expect(parseConfig({ ...DEV, TRUSTED_PROXY_HOPS: '' }).trustedProxyHops).toBe(0);
  });

  it('keeps a path prefix on the API URL', () => {
    expect(parseConfig({ ...DEV, API_URL: 'http://gateway/api/' }).apiUrl).toBe('http://gateway/api');
  });

  it.each([
    ['no APP_ENV', { ...DEV, APP_ENV: undefined }, 'APP_ENV must be'],
    ['an unknown APP_ENV', { ...DEV, APP_ENV: 'prod' }, 'APP_ENV must be'],
    ['no API_URL', { ...DEV, API_URL: undefined }, 'API_URL is required'],
    ['an API_URL that is not a URL', { ...DEV, API_URL: 'api:8080' }, 'API_URL must be http or https'],
    ['an API_URL with credentials', { ...DEV, API_URL: 'http://u:p@api:8080' }, 'API_URL must not carry'],
    ['an API_URL with a query', { ...DEV, API_URL: 'http://api:8080/?x=1' }, 'API_URL must not carry'],
    ['an origin with a path', { ...DEV, PANEL_ORIGIN: 'http://localhost:3000/panel' }, 'PANEL_ORIGIN must be an origin'],
    ['an origin with a fragment', { ...DEV, PANEL_ORIGIN: 'http://localhost:3000/#x' }, 'PANEL_ORIGIN must not carry'],
    ['a negative hop count', { ...DEV, TRUSTED_PROXY_HOPS: '-1' }, 'TRUSTED_PROXY_HOPS must be between 0 and 5'],
    ['too many hops', { ...DEV, TRUSTED_PROXY_HOPS: '6' }, 'TRUSTED_PROXY_HOPS must be between 0 and 5'],
    ['a fractional hop count', { ...DEV, TRUSTED_PROXY_HOPS: '1.5' }, 'TRUSTED_PROXY_HOPS must be between 0 and 5'],
    ['a hop count that is not a number', { ...DEV, TRUSTED_PROXY_HOPS: 'one' }, 'TRUSTED_PROXY_HOPS must be between 0 and 5'],
    ['http in production', { ...PROD, PANEL_ORIGIN: 'http://panel.example.com' }, 'PANEL_ORIGIN must be https in production'],
    ['no trusted hop in production', { ...PROD, TRUSTED_PROXY_HOPS: undefined }, 'TRUSTED_PROXY_HOPS must be at least 1'],
  ])('refuses %s', (_, env, message) => {
    expect(() => parseConfig(env)).toThrow(message);
  });

  it('names every problem in one error', () => {
    expect(() => parseConfig({ APP_ENV: 'production', PANEL_ORIGIN: 'http://x' })).toThrow(
      'panel config: API_URL is required; PANEL_ORIGIN must be https in production; TRUSTED_PROXY_HOPS must be at least 1 in production',
    );
  });
});
