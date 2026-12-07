import { describe, expect, it } from 'vitest';
import { parseConfig } from './config';

const DEV = { APP_ENV: 'development', SITE_URL: 'http://localhost:3001' };
const PROD = { APP_ENV: 'production', SITE_URL: 'https://www.example.com/' };

describe('parseConfig', () => {
  it('reads a development config that is not indexed', () => {
    expect(parseConfig(DEV)).toEqual({
      appEnv: 'development',
      siteUrl: 'http://localhost:3001',
      secure: false,
      indexable: false,
    });
  });

  it('reads a production config, indexed, with no trailing slash', () => {
    expect(parseConfig(PROD)).toEqual({
      appEnv: 'production',
      siteUrl: 'https://www.example.com',
      secure: true,
      indexable: true,
    });
  });

  it('keeps an https staging site out of the index', () => {
    expect(parseConfig({ APP_ENV: 'test', SITE_URL: 'https://staging.example.com' })).toMatchObject({
      secure: true,
      indexable: false,
    });
  });

  it.each([
    ['no APP_ENV', { ...DEV, APP_ENV: undefined }, 'APP_ENV must be'],
    ['an unknown APP_ENV', { ...DEV, APP_ENV: 'prod' }, 'APP_ENV must be'],
    ['no SITE_URL', { ...DEV, SITE_URL: undefined }, 'SITE_URL is required'],
    ['an empty SITE_URL', { ...DEV, SITE_URL: '' }, 'SITE_URL is required'],
    ['a SITE_URL that is not a URL', { ...DEV, SITE_URL: 'www.example.com' }, 'SITE_URL is not a URL'],
    ['a SITE_URL that is not http', { ...DEV, SITE_URL: 'ftp://www.example.com' }, 'SITE_URL must be http or https'],
    ['a SITE_URL with credentials', { ...DEV, SITE_URL: 'https://u:p@www.example.com' }, 'SITE_URL must not carry'],
    ['a SITE_URL with a query', { ...DEV, SITE_URL: 'https://www.example.com/?x=1' }, 'SITE_URL must not carry'],
    ['a SITE_URL with a fragment', { ...DEV, SITE_URL: 'https://www.example.com/#x' }, 'SITE_URL must not carry'],
    ['a SITE_URL with a path', { ...DEV, SITE_URL: 'https://www.example.com/site' }, 'SITE_URL must be an origin'],
    ['http in production', { ...PROD, SITE_URL: 'http://www.example.com' }, 'SITE_URL must be https in production'],
  ])('refuses %s', (_, env, message) => {
    expect(() => parseConfig(env)).toThrow(message);
  });

  it('names every problem in one error', () => {
    expect(() => parseConfig({ APP_ENV: 'staging' })).toThrow(
      'site config: APP_ENV must be development, test or production; SITE_URL is required',
    );
  });
});
