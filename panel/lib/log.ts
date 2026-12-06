type Attrs = Record<string, string | number | boolean | null>;

// logEvent writes one JSON line to the server log. Callers never pass a token, a password
// or a cookie value (security.md §14).
export function logEvent(level: 'warn' | 'error', event: string, attrs: Attrs = {}): void {
  const line = JSON.stringify({ time: new Date().toISOString(), level, event, ...attrs });
  if (level === 'error') {
    console.error(line);
  } else {
    console.warn(line);
  }
}

// describeError names an error for a log line: its name, message and, for a failed
// fetch, the network code of its cause.
export function describeError(err: unknown): string {
  if (!(err instanceof Error)) return 'non-error value thrown';
  const cause = err.cause;
  const code =
    typeof cause === 'object' && cause !== null && 'code' in cause && typeof cause.code === 'string'
      ? ` (${cause.code})`
      : '';
  return `${err.name}: ${err.message}${code}`;
}
