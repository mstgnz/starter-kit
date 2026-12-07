---
title: Authorization
audience: internal
status: active
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: api/internal/service/catalogue.go api/internal/middleware/auth.go api/internal/middleware/context.go api/internal/repository/roles.go api/internal/domain/permission.go api/internal/router/router.go panel/lib/api/types.ts panel/lib/auth/permissions.ts panel/lib/auth/guards.ts panel/lib/panel-nav.ts
lang: en
export: pdf
export_toc: true
---

# Authorization

> Decides whether a signed-in caller may run a route, from the permission catalogue and the roles the caller holds, through grantz.

## 1. Responsibility

- Holds the permission catalogue and writes it to `grantz_permissions` at every boot. A key in the table that the catalogue no longer names is logged as a warning, not deleted.
- Seeds the default roles, `admin` and `viewer`, once, into an empty `grantz_roles`.
- Checks the route's permission before its handler runs: 401 with no caller, 403 and a security event without the permission, a logged 500 when the grants cannot be read.
- Resolves a user's permissions from its roles for the services that need them (`/v1/me`, the target guard, the privileged-session check).
- Lets a superuser pass every check, through the grantz superuser hook.

## 2. Boundary: what it is not responsible for

| Does not | Who does |
|---|---|
| Prove who the caller is | [auth](./auth.md), whose principal this module reads |
| Assign roles to an account | [users](./users.md), `PUT /v1/users/{id}/roles` |
| Decide whether a caller may change one particular account | [users](./users.md), the target guard |
| Hide links in the panel | the panel, `panel/lib/panel-nav.ts`, for display only; the API decides |

## 3. Data it owns

| Table | What it holds | Does anyone else write it |
|---|---|---|
| `grantz_permissions` | The catalogue: one row per permission key. Written at boot only. | no |
| `grantz_roles` | Roles. Seeded once; no route edits them. | no |
| `grantz_role_permissions` | Which permissions each role grants. Seeded once. | no |
| `grantz_user_roles` | Which roles each account holds. | yes: [users](./users.md), the only writer, through `Store.ReplaceUserRoles` |
| `grantz_user_permissions` | Per-account allow or deny exceptions, as grantz publishes them. | no: no route writes it in this version |

## 4. Contract it offers

| What | Kind | Used by |
|---|---|---|
| `Permissions.Require(key)` | HTTP middleware | `router.New`, on every staff route |
| `UserPermissions(ctx, userID)` returns the keys a user holds | interface (`permissionReader`) | users (`Me`, `guardTarget`, `SetRoles`), auth (`privileged`) |
| `service.Catalogue`, `CatalogueKeys()` | Go values | boot (`grantz.Sync`), the panel's permission list (checked by test) |
| `GET /v1/roles` | HTTP, `roles.read` | served by the users handler; listed in [users](./users.md) |

## 5. Invariants

| ID | Rule | Why it exists | Enforced in | Test |
|---|---|---|---|---|
| M-AUTHORIZATION-01 | Every route that is neither public nor self-service requires one catalogue permission. | A route added without one is open to every signed-in account. | `api/internal/router/router.go` `New`, `PublicRoutes`, `SelfServiceRoutes` | `api/internal/router/router_test.go` `TestWalk_EveryStaffRouteNeedsAPermission` |
| M-AUTHORIZATION-02 | A missing permission is a 403 and a kept `authz.denied` event; a failure to read the grants is a logged 500. Neither ever lets the request through. | A check that fails open on a database error is no check. | `api/internal/middleware/auth.go` `Permissions.writeError` | `TestPermissions_Require`, `TestFlow_InviteToSignedInStaffWithItsPermissions` |
| M-AUTHORIZATION-03 | The superuser hook answers yes only for the caller's own id, and only when the caller's account says superuser. | grantz asks the hook about any user id; a hook that answered for others would make every account a superuser in the caller's eyes. | `api/internal/middleware/context.go` `PrincipalIsSuperuser` | `TestGrantzHooks` |
| M-AUTHORIZATION-04 | Grants are read on every check, with no cache. | A role change must apply on the next request on every instance, not after a cache expires on each. | `api/cmd/api/main.go` grantz `CacheTTL: 0` | `TestFlow_RoleChangeEndsAccessAndALoginRightAfterWorks` |
| M-AUTHORIZATION-05 | Every key a default role grants, and every key that marks a privileged session, is in the catalogue. | A role granting a key the catalogue lacks grants nothing, silently. | `api/internal/service/catalogue.go` `DefaultRoles`, `PrivilegedPermissions` | `TestDefaultRoles_UseOnlyCatalogueKeys` |
| M-AUTHORIZATION-06 | Default roles are seeded only into an empty `grantz_roles`; two instances booting at once seed once. | A boot must never overwrite roles a project has edited. | `api/internal/repository/roles.go` `Store.SeedRoles` | `TestRoles_SeedOnceListAndLookUp` |
| M-AUTHORIZATION-07 | The panel names only permission keys the API catalogue defines. | A typo in the panel hides a page from everyone, and no request ever fails to show it. | `panel/lib/api/types.ts` `PERMISSIONS`, read by `panel/lib/panel-nav.ts` and the guards | `panel/lib/panel-nav.test.ts` "names only keys the API catalogue defines" |

Rules that bind more than one module live in the [rule sets](../rules/README.md).

## 7. Flows

- [Invite and password reset](../flows/invite-and-reset.md): an invited account has no role until one is assigned
- [Session refresh](../flows/refresh.md): a role change ends the sessions it affects

## 8. Known limits

- Roles and what they grant are changed in the database; no route edits them in this
  version, and the panel cannot create a role.
- `grantz_user_permissions` exists, as grantz publishes it, but nothing writes it yet.

## Open

none
