import type { routing } from '@/i18n/routing';
import type messages from '@/messages/en.json';

// Types every t('key') against the default locale's messages, so a key that does not exist
// fails typecheck. messages/messages.test.ts keeps the other locales in step with this one.
declare module 'next-intl' {
  interface AppConfig {
    Locale: (typeof routing.locales)[number];
    Messages: typeof messages;
  }
}
