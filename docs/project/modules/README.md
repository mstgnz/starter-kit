# Modules

The project's business units. Each module carries one responsibility, owns its data and
offers a contract to the others.

**What a module file says:** what the module is responsible for, what it is NOT responsible
for, which data it owns, which rules it never breaks. Not how it works; the code says that.

To add a module, start from [_MODULE.md](./_MODULE.md) and add its line to this list in the
same commit.

How the modules connect, and who writes which table, lives in
[integration](../integration.md), not here.

## List

- [Auth](./auth.md) - proves who a staff member is: sign-in, refresh rotation, sign-out, passwords and set-password links
- [Users](./users.md) - staff accounts: invite, list, rename, disable and re-enable, replace roles, the first superuser
- [Authorization](./authorization.md) - the permission catalogue, the seeded roles, and the per-route check through grantz
