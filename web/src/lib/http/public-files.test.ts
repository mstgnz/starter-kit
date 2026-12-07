import { readdirSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { isPublicFile, PUBLIC_FILES } from './public-files';

const APP_DIR = path.join(import.meta.dirname, '../../app');

// The public path of each root file of src/app that is served (Next.js metadata files).
const SERVED_AS: Record<string, string> = {
  'robots.ts': '/robots.txt',
  'sitemap.ts': '/sitemap.xml',
  'icon.svg': '/icon.svg',
};

// Root entries that are no URL of their own: the global stylesheet and error page, and the
// [locale] tree, which proxy.ts routes as pages.
const NOT_SERVED = new Set(['globals.css', 'global-error.tsx', '[locale]']);

describe('PUBLIC_FILES', () => {
  // Folders too: a new src/app/api/ or src/app/.well-known/ would otherwise go through
  // locale routing with no test failing.
  const rootEntries = readdirSync(APP_DIR, { withFileTypes: true }).map((entry) => entry.name);

  it('walks every root entry of src/app', () => {
    expect(rootEntries.length).toBeGreaterThanOrEqual(Object.keys(SERVED_AS).length + NOT_SERVED.size);
  });

  it('names a public path for every served root entry and lists exactly those', () => {
    const served = new Set<string>();
    for (const name of rootEntries) {
      if (NOT_SERVED.has(name)) continue;
      // A new root entry fails here until it is mapped: proxy.ts would send it through
      // locale routing.
      expect(SERVED_AS[name], name).toBeDefined();
      served.add(SERVED_AS[name] ?? '');
    }
    expect(served).toEqual(new Set(PUBLIC_FILES));
  });
});

describe('isPublicFile', () => {
  it.each(['/robots.txt', '/sitemap.xml', '/icon.svg'])('passes %s', (p) => {
    expect(isPublicFile(p)).toBe(true);
  });

  it.each(['/', '/en', '/en/robots.txt', '/en/users/a.b', '/robots.txt/', '/x.svg'])('routes %s as a page', (p) => {
    expect(isPublicFile(p)).toBe(false);
  });
});
