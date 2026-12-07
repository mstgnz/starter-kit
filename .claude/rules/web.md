---
paths:
  - "web/**/*"
---

# Web layer guide

Next.js public / customer-facing site guide, copied from the project kit
(`~/.claude/project-kit/templates/`). The project extends it below and sets `paths:` above to
where its site lives.

## Stack

- Next.js, latest stable (App Router)
- React 19
- TypeScript strict mode
- Tailwind CSS 4 (configured in the global CSS file, no `tailwind.config`)

## Directory

```
web/
├── src/
│   ├── app/                 # App Router (routes, layouts)
│   ├── components/          # Shared components
│   ├── lib/                 # Utilities, API clients
│   ├── messages/            # i18n JSON (en, tr, ...)
│   ├── hooks/
│   └── types/
├── public/
├── next.config.ts
└── package.json
```

## Rendering Strategy

- **Server Components by default.** Client Components only when needed (interactivity, browser-only APIs).
- **Server Actions** for form mutations when latency-tolerant.
- **Static (SSG)** for marketing pages. **ISR** for content that updates rarely.
- Avoid `'use client'` at the top of layouts. Push it to leaf components.
- A page that must be indexed renders its content on the server (Server Component, SSG or ISR). Content that arrives only through a client-side fetch is invisible to search engines.

## Data Fetching

- `fetch` with explicit cache directives (`{ next: { revalidate: 60 } }` or `{ cache: 'no-store' }`).
- Server Components fetch directly. Client Components use SWR or TanStack Query.
- Type all API responses. Never `any`.

## Internationalization

- URL-based locale prefix (`/en/`, `/tr/`).
- Translation keys in `src/messages/{lang}.json`.
- API returns `lang_code`. Web maps to localized string via `apiErrors.<code>`.

## Error Handling

- `error.tsx` and `not-found.tsx` per route segment.
- Wrap risky client trees in error boundaries.
- Toast / notification system for runtime errors visible to the user.

## SEO

- `metadata` export per page.
- `sitemap.ts` and `robots.ts` for production.
- Open Graph + Twitter Card images.

## Performance

- Image optimization via `next/image`.
- Font optimization via `next/font`.
- Avoid client bundle bloat: keep heavy libs server-side.

## Frontend Cleanliness

- Components small, single responsibility.
- Co-locate types with components when they are not reused.
- Avoid prop drilling deeper than 2 levels; lift to context or use a route loader.

## Testing

- Optional. Skip for marketing pages.
- Test critical user flows (checkout, signup) with Playwright if the project warrants it.
- The gate before every deploy is `typecheck`, `lint` and `build`, plus the tests when the app has them.

## Deployment

- A new app ships as a Docker image: `output: 'standalone'`, non-root runtime, built and gated by CI through a Makefile ([`rules/deploy.md`](~/.claude/rules/deploy.md) §1, §3, §4).
- An app already on Vercel stays there until the owner decides otherwise; a move is its own task.

## This project

The site's security rules are in the handbook:
[R-SECURITY-09 to R-SECURITY-11](../../docs/project/rules/security.md). This section says how
the site is built where it differs from the kit text above.

### Every page renders per request

Owner decision, 2026-12-06, an exception to the "Static (SSG)" line above: the site sends a
nonce CSP with nothing `unsafe-*` in production, and Next.js can only stamp a nonce while it
renders, so `await connection()` sits in `app/[locale]/layout.tsx`, `app/[locale]/page.tsx`,
`app/sitemap.ts` and `app/robots.ts`. There is no ISR. The gain: `SITE_URL` and `APP_ENV` are
read at start, so one image serves every environment. Why the alternatives were rejected:
[0001](../../docs/architecture/0001-v2-stack.md).

### Layout as built

- No `public/` folder. The root files are `app/icon.svg`, `app/robots.ts` and
  `app/sitemap.ts`, listed in `lib/http/public-files.ts`; `proxy.ts` gives every other path
  locale routing and the CSP. A test walks `app/` and fails when a new root file is missing
  from that list.
- `app/[locale]/opengraph-image.tsx` draws the share card; `app/[locale]/[...rest]` answers
  404 inside the locale layout.
- The site calls no API and reads no client address.

### Configuration and indexing

`APP_ENV` and `SITE_URL`, checked at start by `lib/config.ts`: `SITE_URL` is an origin, https
in production. Only `APP_ENV=production` is indexable; elsewhere every page carries
`noindex`, the sitemap is empty, and robots.txt still allows crawling so the noindex is seen.
The helpers are `robotsMeta`, `sitemapFor` and `robotsRules` in `lib/seo.ts`.

### Locales and cookies

`en` and `tr`, prefix always, `en` by default. `localeCookie: false`: the site sets no cookie
at all, so it needs no consent banner. `src/messages/tr.json` is the one Turkish-content file
here.
