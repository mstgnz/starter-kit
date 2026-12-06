import { describe, expect, it } from 'vitest';
import { sameOriginRequest } from './request-guard';

const ORIGIN = 'https://panel.example.com';

function headers(values: Record<string, string>): Headers {
  return new Headers(values);
}

describe('sameOriginRequest', () => {
  describe.each(['POST', 'PUT', 'PATCH', 'DELETE', 'post'])('%s', (method) => {
    it('passes a same-origin request from the panel origin', () => {
      expect(sameOriginRequest(method, headers({ 'sec-fetch-site': 'same-origin', origin: ORIGIN }), ORIGIN)).toBe(true);
    });

    it.each([
      ['no headers', {}],
      ['no Sec-Fetch-Site', { origin: ORIGIN }],
      ['no Origin', { 'sec-fetch-site': 'same-origin' }],
      ['a cross-site request', { 'sec-fetch-site': 'cross-site', origin: ORIGIN }],
      ['a same-site request', { 'sec-fetch-site': 'same-site', origin: ORIGIN }],
      ['a typed address', { 'sec-fetch-site': 'none', origin: ORIGIN }],
      ['another origin', { 'sec-fetch-site': 'same-origin', origin: 'https://evil.example' }],
      ['another scheme', { 'sec-fetch-site': 'same-origin', origin: 'http://panel.example.com' }],
      ['the null origin', { 'sec-fetch-site': 'same-origin', origin: 'null' }],
    ])('refuses %s', (_, values) => {
      expect(sameOriginRequest(method, headers(values), ORIGIN)).toBe(false);
    });
  });

  describe.each(['GET', 'HEAD', 'get'])('%s', (method) => {
    it.each([
      ['no Sec-Fetch-Site', {}],
      ['a same-origin request', { 'sec-fetch-site': 'same-origin' }],
    ])('passes %s', (_, values) => {
      expect(sameOriginRequest(method, headers(values), ORIGIN)).toBe(true);
    });

    it.each([
      ['a cross-site request', { 'sec-fetch-site': 'cross-site' }],
      ['a same-site request', { 'sec-fetch-site': 'same-site' }],
      ['a typed address', { 'sec-fetch-site': 'none' }],
    ])('refuses %s', (_, values) => {
      expect(sameOriginRequest(method, headers(values), ORIGIN)).toBe(false);
    });
  });
});
