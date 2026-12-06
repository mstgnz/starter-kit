import { describe, expect, it } from 'vitest';
import { clientIp } from './clientip';

function headers(values: Record<string, string>): Headers {
  return new Headers(values);
}

describe('clientIp', () => {
  it('reads nothing with no trusted hop, whatever the browser sent', () => {
    expect(clientIp(headers({ 'x-forwarded-for': '203.0.113.9', 'x-real-ip': '203.0.113.9' }), 0)).toBeNull();
  });

  it('takes the entry the last trusted proxy appended', () => {
    expect(clientIp(headers({ 'x-forwarded-for': '1.1.1.1, 203.0.113.9' }), 1)).toBe('203.0.113.9');
  });

  it('counts hops from the right, so a browser-sent entry is never read', () => {
    const forged = headers({ 'x-forwarded-for': '1.1.1.1, 203.0.113.9, 10.0.0.2' });
    expect(clientIp(forged, 2)).toBe('203.0.113.9');
  });

  it('trims spaces and accepts IPv6', () => {
    expect(clientIp(headers({ 'x-forwarded-for': ' 2001:db8::1 ' }), 1)).toBe('2001:db8::1');
  });

  it('falls back to X-Real-IP when the chain is shorter than the hops', () => {
    expect(clientIp(headers({ 'x-forwarded-for': '203.0.113.9', 'x-real-ip': '198.51.100.7' }), 2)).toBe('198.51.100.7');
  });

  it('falls back to X-Real-IP when the entry is not an address', () => {
    expect(clientIp(headers({ 'x-forwarded-for': 'unknown', 'x-real-ip': '198.51.100.7' }), 1)).toBe('198.51.100.7');
  });

  it('gives null when nothing is an address', () => {
    expect(clientIp(headers({ 'x-forwarded-for': 'a, b', 'x-real-ip': 'c' }), 1)).toBeNull();
    expect(clientIp(headers({}), 1)).toBeNull();
  });
});
