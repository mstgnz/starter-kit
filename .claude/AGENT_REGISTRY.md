# AGENT_REGISTRY: Starter Kit

The index of this project's `.claude/` directory, from the project kit
(`~/.claude/project-kit/`). Every rules file and subagent is linked here: a layer guide loads
by its `paths:`, and this file is how a session finds the rest. Keep only the rows that exist.

## Layer guides

| Layer  | File                           | Loads for  | Status  |
|--------|--------------------------------|------------|---------|
| API    | [rules/api.md](rules/api.md)       | `api/**/*`    | active  |
| Panel  | [rules/panel.md](rules/panel.md)   | `panel/**/*`  | active  |
| Web    | [rules/web.md](rules/web.md)       | `web/**/*`    | active  |

Status: `active` (in use), `planned` (scope agreed, not built), `deprecated` (do not extend).
A mobile app is planned for a later v2 release; its guide is added with it.

## Topic rules

None yet. The cross-cutting security rules live in the handbook,
[docs/project/rules/security.md](../docs/project/rules/security.md).

A topic file opens by naming the global rule it extends, and is scoped with `paths:` where it
can be.

## Subagents

None yet. A subagent is a flat `agents/<name>.md` with `name` and `description` front matter.

## Global rules

The global rules (`~/.claude/CLAUDE.md`, `~/.claude/rules/`) apply on top of these files and
are never copied here. A project file adds to a global rule or is stricter; it never weakens
or replaces one (global CLAUDE.md §8). Those paths are the maintainer's user-level
configuration, which this repository does not ship; a link to one opens only where it exists.

## Maintenance

- Update this file when a rules file or subagent is added, removed, or changes status.
- Keep it under 200 lines.
- It says which files exist, never what the code does: an index locates, the code is the
  evidence.
