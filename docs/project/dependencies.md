---
title: External dependencies
audience: internal
status: draft
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: api/cmd/api/main.go api/internal/config/config.go api/internal/platform/mail api/internal/platform/worker api/internal/platform/logger api/internal/handler/health.go panel/lib/api/upstream.ts
lang: en
export: pdf
---

# External dependencies

> Services outside our control, and what happens when they go down.

| Service | For | Required | If it goes down | Timeout | Recovery |
|---|---|---|---|---|---|
| PostgreSQL | every account, session, link, role and kept log row | yes | `/readyz` answers 503 and a load balancer stops sending traffic. Every API call that reads or writes answers a logged 500; nobody can sign in or refresh, and the panel shows an error. Log lines still reach stdout; their database copies are dropped with a stdout warning. The public site is unaffected: it never calls the API. Nothing is lost that was committed. | statement 30 s, idle in transaction 60 s, lock wait 5 s (`DB_STATEMENT_TIMEOUT`, `DB_IDLE_IN_TX_TIMEOUT`, `DB_LOCK_TIMEOUT`); readiness ping 2 s; pool of 10 open and 5 idle connections by default | automatic when it returns: the pool reconnects; no retry queue exists or is needed |
| SMTP server | every invite and reset link | yes, for staff to join or recover | The request still succeeds: invites show as sent, the forgot form answers 202. The mail is lost; an error `mail.send_failed` is kept. The command-line superuser invite fails and says so. | dial 10 s, one send 30 s, the background task 45 s | none automatic: staff resend the invite, the user asks for a reset again ([open questions](./open-questions.md) Q-02) |
| <<the reverse proxy or load balancer in front of the panel and the API>> | TLS, and the hops `TRUSTED_PROXY_HOPS` counts | yes | <<nothing is reachable>> | <<the proxy's own>> | <<...>> |

The panel's calls to the API are bounded at 15 s and answer 502 `NETWORK` past it. The
API's mail work runs on 4 workers with a queue of 256; a full queue drops the task with a
kept warning (`mail.dropped`, `auth.reset_dropped`).

## Services that cost money

| Service | Unit cost | Monthly estimate | Is there a cap |
|---|---|---|---|
| PostgreSQL hosting | <<per instance and storage, by provider>> | <<...>> | <<...>> |
| SMTP provider | <<per message, by provider>> | <<...>> | the invite limits (30 per staff member and 3 per address an hour) and the reset limits (3 per address an hour, 5 per client address in 15 minutes) bound what one person can send |

## Lock-in

| Service | Exit difficulty | Alternative | Why we stay |
|---|---|---|---|
| PostgreSQL | medium | another PostgreSQL host is a dump and restore; another database means rewriting the SQL, which relies on partial unique indexes, `FOR SHARE` and `FOR UPDATE` row locks, `clock_timestamp()` and conditional updates | the guards against concurrent requests live in it ([data model](./data-model.md)) |
| SMTP provider | low | any SMTP server with STARTTLS or TLS; only `SMTP_*` settings change | it is a standard protocol |
