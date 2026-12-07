---
paths:
  - "panel/**/*"
---

# Panel layer guide

Next.js admin / internal panel guide, copied from the project kit
(`~/.claude/project-kit/templates/`). The project extends it below and sets `paths:` above to
where its panel lives.
Rendering, i18n and SEO basics come from the kit's
[web guide](~/.claude/project-kit/templates/.claude/rules/web.md); this file adds what a
logged-in, role-gated panel needs.
Legacy Angular panels use the kit's
[Angular panel guide](~/.claude/project-kit/templates/.claude/rules/panel-angular.md).

## Stack

- Next.js, latest stable (App Router), React 19
- TypeScript strict mode
- Tailwind CSS 4 (configured in `app/globals.css`, no `tailwind.config`)
- next-intl
- Zod for form validation; Zustand only when cross-tree client state demands it

## One app or two

A panel and the public site may share one Next.js app as route groups or live apart as
`web/` and `panel/`. Decide per project and record it in the project CLAUDE.md.

## Directory

```
panel/
├── proxy.ts                    # Next 16 request interception (NOT middleware.ts)
├── app/
│   ├── api/proxy/[...path]/    # the single browser → API path
│   └── [locale]/
│       ├── (auth)/             # login, forgot/reset password
│       ├── (admin)/            # one route group per role, each with a guarded layout.tsx
│       ├── (<role>)/<role>/
│       ├── _components/        # shared Sidebar, header, tables, ui/ primitives
│       ├── forbidden/  error.tsx  not-found.tsx
├── lib/
│   ├── api/                    # server.ts, browser.ts, types.ts
│   ├── auth/                   # guards.ts, me.ts, redirect.ts
│   └── panel-nav.ts            # the nav map for every role
└── messages/{en,tr}.json
```

## Auth

- **Tokens never reach JavaScript.** The proxy route moves tokens from the API response into
  httpOnly cookies and strips them from the body. No `Authorization: Bearer` header on the web side.
- The proxy refreshes when the access token has under 60 seconds left, and once on a 401
  with one retry; a second 401 goes to login. One refresh in flight at a time
  ([`rules/security-auth.md`](~/.claude/rules/security-auth.md) "Access and refresh tokens").
- Every role group `layout.tsx` runs a server guard (`requireAdmin`, ...):
  no session → login, wrong role → `/forbidden`, network fault → throw to `error.tsx`. Never send a
  signed-in user to login because the API blinked.
- Sanitize every `?redirect=` value to a same-site path; an open redirect is a phishing tool.
- Guards are UX. The Go API checks auth and ownership on every route regardless (`rules/security.md`).

## Data Fetching

- Two clients: `lib/api/server.ts` (Server Components, forwards cookies, explicit timeout) and
  `lib/api/browser.ts` (Client Components, through `/api/proxy`).
- Both unwrap the API envelope (`body.data`) and return typed results. Never `any`.
- Paginated responses are `{items, pagination}`; read `.items`.
- SSR for the first render, client calls for actions, filters and load-more.
- `params` and `searchParams` are Promises in Next 16: `await params`.

## Business Rules Stay in Go

The panel shows decisions; it never makes them. Price, permission, quota and verdict logic is
computed by the API and rendered as returned. A second copy in TypeScript drifts from the Go one.

## Errors and i18n

- API `lang_code` maps to `apiErrors.<code>` in the messages files; fall back to a generic message.
- Every route segment has `loading.tsx` and `error.tsx`; `error.tsx` is translated.
- Messages files keep key parity across locales.

## Navigation

One data-driven `Sidebar` reading `lib/panel-nav.ts` (`navFor(role)`). No per-role sidebar copies.

## SEO

Panel routes are `noindex` and disallowed in `robots.ts`. Public pages in the same app follow the web template.

## Testing

- Optional for UI rendering; AI-written render tests are usually slop.
- Worth having: messages key parity, API error key parity, guard redirect behaviour.
- Gate: `typecheck`, `lint`, `build`, run by CI before every deploy.

## Deployment

Same as the kit's [web guide](~/.claude/project-kit/templates/.claude/rules/web.md) §Deployment: a new panel ships as a Docker image through the CI gate; a panel already on Vercel stays until the owner decides.

## Frontend Cleanliness (not strict SOLID, but enforced)

- One component, one responsibility. No god-components over ~300 lines.
- Props typed. Avoid `any`.
- `'use client'` on leaf components, not on layouts.
- Reuse a client component across roles with props (`basePath`, `readOnly`) instead of copying it.

## This project

The panel's behaviour is in the handbook: [flows](../../docs/project/flows/README.md) and
[security rules](../../docs/project/rules/security.md). This section says how it is built
where it differs from the kit text above.

### Two apps

The panel (`panel/`, staff only, never indexed) and the public site (`web/`, no sign-in) are
separate apps with separate images. The panel has no `src/` folder.

### Layout as built

- Pages: `app/[locale]/(auth)/{login,forgot-password,set-password}` and one guarded group
  `app/[locale]/(app)/` with the home page, `profile` (change password), `users`,
  `users/[id]` (edit, roles, resend) and `users/invite`.
- Route handlers: `app/api/auth/login`, `app/api/auth/password/{forgot,complete}`,
  `app/api/auth/session/{refresh,logout}` and `app/api/proxy/[...path]`. The refresh cookie's
  path is `/api/auth/session`, so only the refresh and logout handlers ever receive it.

### Guards are by permission, not by role

Roles are data, so a layout or page guards with `requireMe()` or
`requirePermission(<key>)` from `lib/auth/guards.ts`, and the navigation is
`navFor(me)`. Keys come from `PERMISSIONS` in `lib/api/types.ts`, which may name only keys
the API catalogue defines (`lib/panel-nav.test.ts`); `can()` in `lib/auth/permissions.ts`
shapes what a page shows.

### Sessions as built

- The login handler sets both cookies and returns only the user. Completing a set-password
  link does not sign anyone in: the page opens `/login?notice=passwordSet`.
- A page load with no access cookie goes to `GET /api/auth/session/refresh?redirect=<path>`,
  which rotates and answers 303 to the sanitized path, or to login with a reason. A Client
  Component's 401 shares one `POST` refresh per page and retries once (`lib/api/browser.ts`);
  concurrent server refreshes with one token share one API call (`lib/auth/refresh.ts`).
- A refused refresh never clears the cookies: another tab may have just set new ones.

### Requests to the API

- Every call is built by `lib/api/upstream.ts`: headers the panel builds itself, a 15 s
  timeout, and the client address as one fresh `X-Forwarded-For` entry, resolved through
  `TRUSTED_PROXY_HOPS` (`lib/http/clientip.ts`). Nothing the browser sent is passed on.
- Every route handler and the proxy run `sameOriginRequest` first and cap a body at 1 MiB.
- `proxy.ts` sets a per-request nonce CSP on pages, and the security headers plus
  `Cache-Control: no-store` on `/api/*`.

### Configuration

`APP_ENV`, `API_URL`, `PANEL_ORIGIN` and `TRUSTED_PROXY_HOPS`, parsed by `lib/config.ts` and
checked at start through `instrumentation.ts`; production refuses an origin that is not https and zero trusted hops. There
is no `NEXT_PUBLIC_*` value.

### Known gaps

[Open questions](../../docs/project/open-questions.md) Q-05 (a failed sign-out is not shown),
Q-08 (sign-in over plain http on a host other than localhost) and Q-09 (a dotted last path
segment skips the CSP).
