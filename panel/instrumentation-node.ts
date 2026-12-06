import { panelConfig } from './lib/config';
import { describeError, logEvent } from './lib/log';

// Next.js only logs an error thrown from register() and keeps serving, so a bad
// environment ends the process here: the orchestrator sees a failed start rather than a
// panel that answers every page with 500.
try {
  panelConfig();
} catch (err) {
  logEvent('error', 'config.invalid', { error: describeError(err) });
  process.exit(1);
}
