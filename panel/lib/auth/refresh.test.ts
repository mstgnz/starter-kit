import { describe, expect, it, vi } from 'vitest';
import { singleFlight, type RefreshOutcome } from './refresh';

function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const OUTCOME = { ok: false, reply: { status: 401, envelope: null, retryAfter: null } } as unknown as RefreshOutcome;

describe('singleFlight', () => {
  it('gives concurrent callers with one token one rotation and the same result', async () => {
    const gate = deferred<RefreshOutcome>();
    const rotate = vi.fn(() => gate.promise);
    const refresh = singleFlight(rotate);

    const calls = Array.from({ length: 10 }, () => refresh('token-a', '203.0.113.9'));
    gate.resolve(OUTCOME);
    const results = await Promise.all(calls);

    expect(rotate).toHaveBeenCalledTimes(1);
    expect(rotate).toHaveBeenCalledWith('token-a', '203.0.113.9');
    expect(new Set(results)).toEqual(new Set([OUTCOME]));
  });

  it('rotates different tokens separately', async () => {
    const rotate = vi.fn(async () => OUTCOME);
    const refresh = singleFlight(rotate);

    await Promise.all([refresh('token-a', null), refresh('token-b', null)]);
    expect(rotate).toHaveBeenCalledTimes(2);
  });

  it('keeps nothing once the call ends, so a later caller asks the API again', async () => {
    const rotate = vi.fn(async () => OUTCOME);
    const refresh = singleFlight(rotate);

    await refresh('token-a', null);
    await refresh('token-a', null);
    expect(rotate).toHaveBeenCalledTimes(2);
  });

  it('forgets a failed call too', async () => {
    const gate = deferred<RefreshOutcome>();
    const rotate = vi.fn().mockReturnValueOnce(gate.promise).mockResolvedValueOnce(OUTCOME);
    const refresh = singleFlight(rotate);

    const first = refresh('token-a', null);
    gate.reject(new Error('api unavailable'));
    await expect(first).rejects.toThrow('api unavailable');
    await expect(refresh('token-a', null)).resolves.toBe(OUTCOME);
    expect(rotate).toHaveBeenCalledTimes(2);
  });
});
