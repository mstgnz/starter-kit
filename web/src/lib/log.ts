type Attrs = Record<string, string | number | boolean | null>;

// logEvent writes one JSON line to the server log.
export function logEvent(level: 'warn' | 'error', event: string, attrs: Attrs = {}): void {
  const line = JSON.stringify({ time: new Date().toISOString(), level, event, ...attrs });
  if (level === 'error') {
    console.error(line);
  } else {
    console.warn(line);
  }
}

// describeError names an error for a log line: its name and message.
export function describeError(err: unknown): string {
  if (!(err instanceof Error)) return 'non-error value thrown';
  return `${err.name}: ${err.message}`;
}
