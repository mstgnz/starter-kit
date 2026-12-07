// The root files src/app serves. proxy.ts sends them past locale routing, which would
// otherwise redirect /robots.txt to /en/robots.txt. A path is listed here by name, never
// matched by its extension: /en/users/a.b is a page path and gets the page headers.
// public-files.test.ts keeps this list equal to the root entries of src/app, folders too.
export const PUBLIC_FILES: ReadonlySet<string> = new Set(['/robots.txt', '/sitemap.xml', '/icon.svg']);

export function isPublicFile(pathname: string): boolean {
  return PUBLIC_FILES.has(pathname);
}
