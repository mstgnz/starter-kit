import { describe, expect, it } from 'vitest';
import { contentSecurityPolicy, securityHeaders } from './security-headers';

function directives(csp: string): Map<string, string> {
  return new Map(
    csp.split('; ').map((d) => {
      const [name = '', ...values] = d.split(' ');
      return [name, values.join(' ')];
    }),
  );
}

describe('securityHeaders', () => {
  it('sends HSTS without preload only over https', () => {
    expect(securityHeaders({ secure: true, indexable: true })['Strict-Transport-Security']).toBe(
      'max-age=31536000; includeSubDomains',
    );
    expect(securityHeaders({ secure: false, indexable: false })).not.toHaveProperty('Strict-Transport-Security');
  });

  it('sends noindex only when the site is not indexable', () => {
    expect(securityHeaders({ secure: true, indexable: false })['X-Robots-Tag']).toBe('noindex, nofollow');
    expect(securityHeaders({ secure: true, indexable: true })).not.toHaveProperty('X-Robots-Tag');
  });

  it('denies framing and sniffing and keeps only the origin as referrer', () => {
    expect(securityHeaders({ secure: false, indexable: true })).toMatchObject({
      'X-Content-Type-Options': 'nosniff',
      'X-Frame-Options': 'DENY',
      'Referrer-Policy': 'strict-origin-when-cross-origin',
      'Cross-Origin-Opener-Policy': 'same-origin',
    });
  });
});

describe('contentSecurityPolicy', () => {
  const prod = directives(contentSecurityPolicy('n0nce', { dev: false, secure: true }));

  it('runs scripts and styles only with the nonce in production', () => {
    expect(prod.get('script-src')).toBe("'self' 'nonce-n0nce' 'strict-dynamic'");
    expect(prod.get('style-src')).toBe("'self' 'nonce-n0nce'");
  });

  it('allows nothing unsafe in production', () => {
    for (const [name, value] of prod) {
      expect(value, name).not.toContain('unsafe');
    }
  });

  it('locks down the remaining sources', () => {
    expect(prod.get('default-src')).toBe("'self'");
    expect(prod.get('object-src')).toBe("'none'");
    expect(prod.get('frame-ancestors')).toBe("'none'");
    expect(prod.get('base-uri')).toBe("'self'");
    expect(prod.get('form-action')).toBe("'self'");
    expect(prod.has('upgrade-insecure-requests')).toBe(true);
  });

  it('upgrades requests only over https', () => {
    expect(directives(contentSecurityPolicy('n', { dev: false, secure: false })).has('upgrade-insecure-requests')).toBe(false);
  });

  it('adds what React dev tooling needs only in development', () => {
    const dev = directives(contentSecurityPolicy('n', { dev: true, secure: false }));
    expect(dev.get('script-src')).toContain("'unsafe-eval'");
    expect(dev.get('style-src')).toContain("'unsafe-inline'");
  });
});
