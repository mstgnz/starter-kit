import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fullLoad } from './navigation';

const assign = vi.fn<(url: string) => void>();

beforeEach(() => {
  vi.stubGlobal('window', { location: { assign } });
});

afterEach(() => {
  assign.mockReset();
  vi.unstubAllGlobals();
});

describe('fullLoad', () => {
  it('opens a same-origin path', () => {
    fullLoad('/tr/login?notice=passwordSet');
    expect(assign).toHaveBeenCalledWith('/tr/login?notice=passwordSet');
  });

  it.each([['//evil.example'], ['/\\evil.example'], ['https://evil.example/'], ['javascript:alert(1)'], ['']])(
    'opens the root instead of %s',
    (path) => {
      fullLoad(path);
      expect(assign).toHaveBeenCalledWith('/');
    },
  );
});
