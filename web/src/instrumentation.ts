// Runs once when the server starts, before it serves a request. The config check uses
// Node APIs, so it lives in its own module that only the Node runtime loads.
export async function register(): Promise<void> {
  if (process.env.NEXT_RUNTIME === 'nodejs') {
    await import('./instrumentation-node');
  }
}
