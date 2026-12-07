# Security policy

## Reporting a vulnerability

Report it privately through GitHub: the repository's **Security** tab, then
**Report a vulnerability**. Do not open a public issue or pull request for it.

Include what you can of:

1. The commit or release you tested.
2. The steps that reproduce it.
3. What an attacker gains.

## Scope

In scope: the API (`api/`), the panel (`panel/`), the public site (`web/`), the database
scripts in `scripts/` and the CI workflow. `docker-compose.yml` is for local development
only and is not hardened for production.

Version 2 shares no code with version 1 (`v1.5.1` and earlier).

## Known limits

Some limits are written down and not yet decided, such as rate limits counted per API process.
They are listed in [open questions](./docs/project/open-questions.md). A report that shows
one of them is worse than described there is welcome.

The rules the code keeps, each with the test that pins it, are in
[the security rules](./docs/project/rules/security.md).
