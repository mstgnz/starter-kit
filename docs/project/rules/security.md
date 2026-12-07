---
title: Security rules
audience: internal
status: active
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: api/internal/router/router.go api/internal/middleware api/internal/config api/internal/handler/handler.go api/internal/platform/accesstoken api/internal/platform/clientip api/internal/platform/response api/internal/platform/security api/internal/service/auth.go scripts/db-roles.sql panel/proxy.ts panel/lib/http panel/lib/auth/cookies.ts panel/lib/auth/redirect.ts panel/lib/api/upstream.ts panel/lib/config.ts web/src/proxy.ts web/src/lib/http web/src/lib/config.ts web/src/lib/seo.ts
lang: en
export: pdf
export_toc: true
---

# Security rules

> The rules that keep the API, the panel and the public site safe together; each app enforces its part, and none of them can see whether the others still do.

## 1. Scope

These rules bind every route of the API, every page and route handler of the panel, and
every page of the public site. A rule that one module keeps alone is that module's
invariant instead ([auth](../modules/auth.md), [users](../modules/users.md),
[authorization](../modules/authorization.md)).

| Binds | Where it applies |
|---|---|
| API router and middleware | every route, the 404 and 405 fallbacks |
| API config and boot | every process start, the command line included |
| Panel proxy, route handlers and pages | every request the panel serves |
| Public site | every page, the sitemap and robots.txt |
| Database roles | the application role the API connects as |

## 2. Rules

### R-SECURITY-01 A token on every route that is not public

| | |
|---|---|
| Rule | Every API route outside `PublicRoutes` requires an access token that verifies and was issued after the account's revocation floor, for an `active` account. |
| Why it exists | A new route is closed until someone names it public; forgetting a check then fails safe. |
| Enforced in | `api/internal/router/router.go` `New` (the protected group); `api/internal/middleware/auth.go` `Authn`; `api/internal/service/auth.go` `AuthService.Authenticate` |
| Test | `api/internal/router/router_test.go` `TestWalk_EveryNonPublicRouteNeedsAToken`; `api/internal/middleware/middleware_test.go` `TestAuthn`; `api/internal/service/auth_test.go` `TestAuthenticate_Floor` |
| If broken | data leak; an ended session keeps working |
| Exception | none |

### R-SECURITY-02 A permission on every staff route

| | |
|---|---|
| Rule | Every route outside `PublicRoutes` and `SelfServiceRoutes` requires a catalogue permission, resolved from the role rows on each request, never from a token claim. |
| Why it exists | Signed in is not allowed. A role change must take effect on the next request, not when a token expires. |
| Enforced in | `api/internal/router/router.go` `New`; `api/internal/middleware/auth.go` `Permissions.Require` |
| Test | `TestWalk_EveryStaffRouteNeedsAPermission`; `TestPermissions_Require`; `TestFlow_RoleChangeEndsAccessAndALoginRightAfterWorks` |
| If broken | privilege escalation |
| Exception | none |

### R-SECURITY-03 Rate limits on every public auth route and every route that sends mail

| | |
|---|---|
| Rule | Every public auth route (`/v1/auth/...`) and every route in `MailRoutes` is limited per client address in the router; sign-in, reset, password change and invites are also limited per account or address in the service. |
| Why it exists | These routes are reachable without a session or cost a mail; unlimited, they invite password guessing and turn the server into a mail cannon. |
| Enforced in | `api/internal/router/router.go` `New`; `api/internal/middleware/auth.go` `RateLimit`; `api/internal/service/limits.go` `RateLimits` |
| Test | `TestWalk_EveryPublicAuthRouteIsRateLimited`; `TestWalk_EveryMailRouteIsRateLimited`; `TestRateLimit`; `TestLogin_EmailLimit`; `TestInviteMails_AreLimitedPerCallerAndPerAddress` |
| If broken | account takeover by guessing; mail abuse; cost |
| Exception | the limits are counted per process ([open questions](../open-questions.md) Q-01) |

### R-SECURITY-04 The client address comes from the trusted hops only

| | |
|---|---|
| Rule | The API and the panel each read the client address as the entry `TRUSTED_PROXY_HOPS` from the right of `X-Forwarded-For`, never the leftmost; with no trusted hop, the socket address. |
| Why it exists | A browser can send any `X-Forwarded-For`; proxies append to it. Read from the left, every request picks its own address and per-address limits count nothing. |
| Enforced in | `api/internal/platform/clientip/clientip.go` `Resolver.IP`, through `api/internal/middleware/request.go` `ClientIP`; `panel/lib/http/clientip.ts` `clientIp` |
| Test | `api/internal/platform/clientip` `TestIP`; `TestClientIP_StoresTheResolvedAddress`; `panel/lib/http/clientip.test.ts` "counts hops from the right, so a browser-sent entry is never read" |
| If broken | rate limits and security events count nothing |
| Exception | none |

### R-SECURITY-05 The panel builds every header it sends upstream

| | |
|---|---|
| Rule | The panel sends the API only headers it built itself, with the client address as one fresh `X-Forwarded-For` entry; nothing the browser sent is passed through. |
| Why it exists | The API trusts one hop in front of it: the panel. A passed-through header would let the browser speak as that hop. |
| Enforced in | `panel/lib/api/upstream.ts` `callUpstream` |
| Test | `panel/lib/api/upstream.test.ts` "builds every header itself and sends the client address as one fresh entry" |
| If broken | R-SECURITY-04 is defeated through the panel |
| Exception | none |

### R-SECURITY-06 Tokens live only in httpOnly cookies

| | |
|---|---|
| Rule | The access and refresh tokens are set only as httpOnly, SameSite=Lax cookies, `Secure` over https; the refresh cookie's path is `/api/auth/session`, so only the refresh and sign-out routes receive it. No page script ever holds a token. |
| Why it exists | A script on the page, injected or from a dependency, can then never read or send a token elsewhere. |
| Enforced in | `panel/lib/auth/cookies.ts` `sessionCookies`, `clearedCookies` |
| Test | `panel/lib/auth/cookies.test.ts` "sets both cookies httpOnly, SameSite=Lax, on their own paths" and "expires each cookie on the path it was set on" |
| If broken | session theft by XSS |
| Exception | none |

### R-SECURITY-07 The panel refuses requests from other sites

| | |
|---|---|
| Rule | Every panel route handler and the proxy refuse a request whose `Sec-Fetch-Site` is not `same-origin` or whose `Origin` is not the panel's; a GET may also come with no `Sec-Fetch-Site`. The page-load refresh is the one exception, below. |
| Why it exists | The cookies ride along with any request the browser makes; this guard is the cross-site request forgery defence. |
| Enforced in | `panel/lib/http/request-guard.ts` `sameOriginRequest`, called from `panel/lib/api/forward.ts` `forwardPost`, the proxy route and the session routes |
| Test | `panel/lib/http/request-guard.test.ts` "passes a same-origin request from the panel origin" and "refuses %s" |
| If broken | a page elsewhere acts as the signed-in staff member |
| Exception | `GET /api/auth/session/refresh` accepts any site, because a link from mail arrives cross-site. It can only renew the visitor's own session and redirect to a sanitized panel path. This is part of the session design, not a granted exception. Sign-in over plain http on a host other than localhost is refused by this guard ([open questions](../open-questions.md) Q-08). |

### R-SECURITY-08 Redirect targets stay on the panel

| | |
|---|---|
| Rule | Every redirect target taken from a request passes `sanitizeRedirect`: one leading `/`, no second `/` or `\`, no control character; anything else becomes the fallback. |
| Why it exists | An open redirect on the sign-in page sends staff to a look-alike site straight after a real sign-in. |
| Enforced in | `panel/lib/auth/redirect.ts` `sanitizeRedirect`, `pageTarget` |
| Test | `panel/lib/auth/redirect.test.ts` `sanitizeRedirect` "refuses %s"; `pageTarget` "sends a route handler path home" |
| If broken | phishing through the panel's own address |
| Exception | none |

### R-SECURITY-09 A nonce CSP on every page

| | |
|---|---|
| Rule | Every HTML response of the panel and the public site carries a Content-Security-Policy with a fresh nonce per request; in production, scripts and styles run only with that nonce and nothing `unsafe-*` is allowed. The API's policy allows nothing at all. |
| Why it exists | An injected script without the nonce does not run, which turns most XSS into nothing. |
| Enforced in | `panel/proxy.ts` `proxy` with `panel/lib/http/security-headers.ts` `contentSecurityPolicy`; `web/src/proxy.ts` `proxy` with `web/src/lib/http/security-headers.ts` `contentSecurityPolicy`; `api/internal/middleware/request.go` `SecurityHeaders` |
| Test | `panel/lib/http/security-headers.test.ts` and `web/src/lib/http/security-headers.test.ts`: "runs scripts and styles only with the nonce in production", "allows nothing unsafe in production"; `TestSecurityHeaders` |
| If broken | XSS runs |
| Exception | Development adds what React's tooling needs; production never does. Known gap: the panel's proxy treats any path whose last segment holds a dot as a file, so such a path renders the panel's 404 page without the CSP ([open questions](../open-questions.md) Q-09). The public site lists its real files and has no such gap. |

### R-SECURITY-10 HSTS over https, without preload

| | |
|---|---|
| Rule | `Strict-Transport-Security: max-age=31536000; includeSubDomains` is sent by the API in production and by the panel and the site when their origin is https; `preload` is never sent. |
| Why it exists | After the first visit the browser refuses plain http, so a network attacker cannot strip https. `preload` binds every subdomain for months and is hard to undo, so a project adds it when it submits its own domain. |
| Enforced in | `api/internal/middleware/request.go` `SecurityHeaders`; `panel/lib/http/security-headers.ts` `securityHeaders`; `web/src/lib/http/security-headers.ts` `securityHeaders` |
| Test | `TestSecurityHeaders`; `panel/lib/http/security-headers.test.ts` and `web/src/lib/http/security-headers.test.ts` "sends HSTS without preload only over https" |
| If broken | downgrade to http; or, with preload, a domain locked to https before it is ready |
| Exception | no `preload` (§4) |

### R-SECURITY-11 Only production is indexed

| | |
|---|---|
| Rule | The public site is indexable only with `APP_ENV=production`. Elsewhere every page carries `X-Robots-Tag: noindex` and a noindex, nofollow meta tag, and the sitemap is empty. robots.txt never blocks crawling, so crawlers can see the noindex. The panel is never indexable. |
| Why it exists | A staging site in a search index competes with production and shows unfinished content. |
| Enforced in | `web/src/lib/config.ts` `parseConfig`; `web/src/lib/seo.ts` `robotsMeta`, `sitemapFor`, `robotsRules`; `web/src/lib/http/security-headers.ts` `securityHeaders`; `panel/lib/http/security-headers.ts` `securityHeaders` |
| Test | `web/src/lib/config.test.ts` "keeps an https staging site out of the index"; `web/src/lib/seo.test.ts` `indexing` (three cases); `web/src/lib/http/security-headers.test.ts` "sends noindex only when the site is not indexable"; `panel/lib/http/security-headers.test.ts` "denies framing, sniffing, referrers and indexing" |
| If broken | staging content in search results |
| Exception | none |

### R-SECURITY-12 No secret value reaches a log

| | |
|---|---|
| Rule | The boot summary names each secret only as set or unset with its length; the request log carries method, path, status, size, duration and address, never the query, a header or a body; security events name the account, never a password or token. |
| Why it exists | Logs are kept for months and read by more people than the secrets are. |
| Enforced in | `api/internal/config/config.go` `Config.Summary`, `presence`; `api/internal/middleware/request.go` `RequestLogger` |
| Test | `api/internal/config/config_test.go` `TestSummary_CarriesNoSecretValue`; `TestRequestLogger_OneLineWithoutTheQuery` |
| If broken | secrets and tokens leak through the logs |
| Exception | none |

### R-SECURITY-13 Production refuses an unsafe configuration

| | |
|---|---|
| Rule | In production the API refuses to start with a panel URL that is not https or SMTP without TLS; the panel refuses an origin that is not https or zero trusted hops; the site refuses a `SITE_URL` that is not https. Every app reports all problems at once and exits. |
| Why it exists | A development default carried into production fails silently; a refusal at start fails loudly, before the first request. |
| Enforced in | `api/internal/config/config.go` `Config.validate`; `panel/lib/config.ts` `parseConfig`; `web/src/lib/config.ts` `parseConfig` |
| Test | `TestLoad_ProductionRules`; `panel/lib/config.test.ts` "refuses %s" (http in production, no trusted hop in production) |
| If broken | links and mail over plain text; the client address read wrong |
| Exception | none |

### R-SECURITY-14 Errors say nothing about the inside

| | |
|---|---|
| Rule | Every service sentinel maps to its own status and code; anything else, a panic included, is answered as a 500 with the request ID only, and logged with its detail. The 404 and 405 fallbacks answer in the same envelope. |
| Why it exists | An unknown error answered as 4xx blames the client and hides our fault; an error text in a response tells an attacker how the system is built. |
| Enforced in | `api/internal/handler/handler.go` `writeError`, `internalError`; `api/internal/router/router.go` `New` |
| Test | `TestEverySentinelIsMapped`; `TestWriteError_MapsSentinelsLimitsAndTheUnknown`; `TestFallbacksAnswerInTheEnvelope`; `TestLangCodes_EveryCodeHasPanelMessages` |
| If broken | detail leaks to clients; our failures look like theirs |
| Exception | none |

### R-SECURITY-15 A panic is logged, then answered

| | |
|---|---|
| Rule | The panic logger is mounted inside chi's Recoverer, so a panic is written to the kept log with its stack before the 500 is sent. |
| Why it exists | Mounted the other way round, the Recoverer swallows the panic first and production crashes leave no trace. |
| Enforced in | `api/internal/router/router.go` `New`; `api/internal/middleware/request.go` `PanicLogger` |
| Test | `TestPanicLogger_InsideRecoverer`; `TestPanicIsLoggedAndAnswered` |
| If broken | crashes go unseen |
| Exception | none |

### R-SECURITY-16 The account DTO carries no secret state

| | |
|---|---|
| Rule | No API response carries an account's password hash or revocation floor; every response that returns an account builds it through one DTO. |
| Why it exists | The hash is an offline guessing target, and the floor tells an attacker when sessions were last ended. |
| Enforced in | `api/internal/handler/handler.go` `userDTO`, `toUserDTO` |
| Test | `TestUserDTO_NeverCarriesTheHashOrTheFloor` |
| If broken | data leak |
| Exception | none |

### R-SECURITY-17 Access tokens are verified strictly

| | |
|---|---|
| Rule | An access token is accepted only if signed with HS256 under the configured secret of at least 32 bytes, with the expected `iss` and `aud`, a future `exp`, and a `sub` and `iat`. |
| Why it exists | A verifier that trusts the token's own header accepts `alg: none` or a token signed for another service. |
| Enforced in | `api/internal/platform/accesstoken/accesstoken.go` `Issuer.Verify`, `New` |
| Test | `api/internal/platform/accesstoken` `TestVerify_Rejections` |
| If broken | forged sessions |
| Exception | none |

### R-SECURITY-18 Passwords and tokens are stored only as hashes

| | |
|---|---|
| Rule | Passwords are stored as bcrypt at cost 12 or more; refresh and link tokens are 32 random bytes stored only as their SHA-256 hash. |
| Why it exists | A copy of the database must not hand out working passwords or sessions. |
| Enforced in | `api/internal/service/auth.go` `PasswordHashCost`; `api/internal/platform/security` `NewOpaqueToken`, `HashToken` |
| Test | `api/internal/service/auth_test.go` `TestMain` refuses to run below cost 12; `TestOpaqueToken_ShapeAndHash` |
| If broken | a database leak becomes an account takeover |
| Exception | none |

### R-SECURITY-19 A request body is read one way

| | |
|---|---|
| Rule | The API reads every JSON body through one decoder that stops at 1 MiB and refuses unknown fields and trailing data; the panel refuses a body over 1 MiB before forwarding it. |
| Why it exists | An unknown field such as `is_superuser` is refused instead of ignored, which closes mass assignment; the cap closes memory exhaustion. |
| Enforced in | `api/internal/platform/response/response.go` `ReadJSON`, `MaxBodyBytes`; `panel/lib/http/body.ts` `readCapped` |
| Test | `api/internal/platform/response` `TestReadJSON`; the panel side has no test of its own (Q-07) |
| If broken | mass assignment; memory exhaustion |
| Exception | none |

### R-SECURITY-20 The application role cannot change the schema

| | |
|---|---|
| Rule | The API connects as `starter_app`, which may read and write rows and use sequences, and nothing more; migrations run as `starter_writer`, which owns the schema. |
| Why it exists | An injection or a bug in the API can then never drop or alter a table. |
| Enforced in | `scripts/db-roles.sql` |
| Test | `api/internal/repository` `TestAppRole_CannotChangeTheSchema` |
| If broken | one bug destroys the schema |
| Exception | none |

## 3. Checks

| Rule | How it is checked |
|---|---|
| R-SECURITY-01 | `TestWalk_EveryNonPublicRouteNeedsAToken`, `TestAuthn`, `TestAuthenticate_Floor` |
| R-SECURITY-02 | `TestWalk_EveryStaffRouteNeedsAPermission`, `TestPermissions_Require` |
| R-SECURITY-03 | `TestWalk_EveryPublicAuthRouteIsRateLimited`, `TestWalk_EveryMailRouteIsRateLimited`, `TestRateLimit` |
| R-SECURITY-04 | `TestIP`, `TestClientIP_StoresTheResolvedAddress`, `panel/lib/http/clientip.test.ts` |
| R-SECURITY-05 | `panel/lib/api/upstream.test.ts` |
| R-SECURITY-06 | `panel/lib/auth/cookies.test.ts` |
| R-SECURITY-07 | `panel/lib/http/request-guard.test.ts` |
| R-SECURITY-08 | `panel/lib/auth/redirect.test.ts` |
| R-SECURITY-09 | both `security-headers.test.ts` files, `TestSecurityHeaders` |
| R-SECURITY-10 | both `security-headers.test.ts` files, `TestSecurityHeaders` |
| R-SECURITY-11 | `web/src/lib/config.test.ts`, `web/src/lib/seo.test.ts`, both `security-headers.test.ts` files |
| R-SECURITY-12 | `TestSummary_CarriesNoSecretValue`, `TestRequestLogger_OneLineWithoutTheQuery` |
| R-SECURITY-13 | `TestLoad_ProductionRules`, `panel/lib/config.test.ts` |
| R-SECURITY-14 | `TestEverySentinelIsMapped`, `TestWriteError_MapsSentinelsLimitsAndTheUnknown`, `TestFallbacksAnswerInTheEnvelope` |
| R-SECURITY-15 | `TestPanicLogger_InsideRecoverer`, `TestPanicIsLoggedAndAnswered` |
| R-SECURITY-16 | `TestUserDTO_NeverCarriesTheHashOrTheFloor` |
| R-SECURITY-17 | `TestVerify_Rejections` |
| R-SECURITY-18 | `TestMain` in `api/internal/service/auth_test.go`, `TestOpaqueToken_ShapeAndHash` |
| R-SECURITY-19 | `TestReadJSON`; the panel cap is open as Q-07 |
| R-SECURITY-20 | `TestAppRole_CannotChangeTheSchema` |

The walks in `api/internal/router/router_test.go` enumerate the live router, so a new route
that fits no list fails until someone decides where it belongs.

## 4. Exceptions granted

| Rule | Exception | Approved by | Date | Temporary |
|---|---|---|---|---|
| R-SECURITY-10 | HSTS is sent without `preload`, against the usual baseline that includes it. | the owner | 2026-12-06 | until a project submits its domain to the preload list |
