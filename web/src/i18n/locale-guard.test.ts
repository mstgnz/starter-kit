import { readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';

const LOCALE_DIR = path.join(import.meta.dirname, '../app/[locale]');

// Route handlers and generated metadata files answer on their own, outside the locale
// layout's guard, and a prefetch request reaches them without proxy.ts. Each one must
// refuse an unknown first segment itself.
const ROUTE_FILE = /^(route|opengraph-image|twitter-image|icon|apple-icon|sitemap|manifest)\.(ts|tsx|js|jsx)$/;

function routeFiles(): string[] {
  return readdirSync(LOCALE_DIR, { recursive: true, encoding: 'utf8' }).filter((f) => ROUTE_FILE.test(path.basename(f)));
}

describe('locale guard', () => {
  it('guards every page through the locale layout', () => {
    expect(readFileSync(path.join(LOCALE_DIR, 'layout.tsx'), 'utf8')).toContain('hasLocale(routing.locales, locale)');
  });

  it('finds the route files under [locale]', () => {
    expect(routeFiles()).toContain('opengraph-image.tsx');
  });

  it.each(routeFiles())('%s checks the locale itself', (file) => {
    expect(readFileSync(path.join(LOCALE_DIR, file), 'utf8')).toContain('isLocale(');
  });
});
