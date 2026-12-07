# Architecture

How the system is put together, and why it was put together that way.

**Belongs here:** the system overview, decision records including the
alternatives that were rejected and the reason, data model notes, integration
and adapter contracts, diagrams with a state badge on every box.

**Does not belong here:** step-by-step procedures, which are `ops/`. API
reference generated from code, which belongs beside the code.

**Rule on decisions:** a decision record without its rejected alternatives is a
description, not a decision. The next person will re-open the question if the
reason is missing, and they will be right to.

**Rule on diagrams:** every component carries a state badge, `WORKING` /
`DESIGN` / `OPEN`. A diagram without them shows a plan as if it were a system,
and that is how a plan ends up in a customer's hands as a promise.

## Contents

- [0001 The v2 stack](./0001-v2-stack.md) - why v2 is a rewrite: Go with sqlx, two Next.js apps, the panel's cookie session, a nonce CSP on every page, and what was rejected
