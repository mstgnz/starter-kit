# Contributing

Issues and pull requests are welcome. A security problem goes through
[SECURITY.md](./SECURITY.md), never a public issue.

## Before you open a pull request

1. Read the [project handbook](./docs/project/README.md) for the part you change, and answer
   [the change gate](./docs/project/change-gate.md). A change that breaks a written invariant
   or rule is discussed in an issue first.
2. Run `make check`. It must pass: lint, the API's unit and integration tests with `-race`
   against a throwaway Postgres, the coverage floor in `api/.coverage-floor`, and the panel's
   and the site's lint, typecheck, tests and build. You need Go, Node (the version in
   `.nvmrc`) and Docker.
3. A bug fix comes with a test that fails without the fix.
4. A schema change is a new dated file in `migrations/` with its undo SQL in the header, plus
   `make schema` in the same commit. Never edit a migration that has been released.
5. Update the handbook file your change makes untrue (a module, flow or rule set), then run
   `make docs-check`.

## Style

- Code, comments, documents and commit messages are in English. The only Turkish files are
  the two `tr.json` message files.
- Go: `gofmt` and the linters in `api/.golangci.yml`. TypeScript: the repository's ESLint
  and TypeScript settings.
- A commit message is one imperative line.
- No secret value in any file, log line or test. Configuration is read from the environment;
  `.env.example` files name the variables and hold no values.
