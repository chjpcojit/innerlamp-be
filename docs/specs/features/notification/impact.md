# Impact — notification inbox + push (P1c)

Status: implemented — pending merge, 2026-12-09. Scope: backend only.
Spec: `requirements.md` v1.3 · `design.md` v1.3 · contract `openapi.yaml` v4.2.0.
reviewed_by: ⚔ Đạo Sư ⚔ (Tech Lead)
reviewed_at: 2026-12-09

## C-level (C0–C3)

- **C0 — What ships.** An in-app notification inbox with an unread badge,
  mark-read / read-all, an account push switch, and push-address registration for
  iOS and Android. The first producer is the memorial reminder job (sổ giỗ Phase 10).
- **C1 — User impact.** Users see reminders inside the app even when OS push is
  denied, and can turn push off per account without losing the inbox. A token held
  by another account with an active session cannot be taken over (`409`); it moves
  only after that session is revoked/expired.
- **C2 — Risk.** Push delivery depends on Firebase (project + APNs key, A-1) and
  production credentials. Enabled push without them fails startup/run (fail-fast);
  with push disabled the inbox still works. No breaking wire change apart from the
  new `409` on push-token registration.
- **C3 — Rollback.** Set `notification.push.enabled=false` (inbox keeps working,
  no push) or revert the deploy; migration `0042` is additive and can stay.

## B-level (B0–B3)

- **B0 — Contract.** `4.2.0` adds `409 PUSH_TOKEN_CONFLICT` for
  `PUT /v1/users/me/push-tokens` (`details.field="token"`); no other wire change.
  Both `openapi.yaml` copies are byte-identical.
- **B1 — Migration.** `0042` adds `notifications`, `user_push_tokens` and
  `users.push_notifications_enabled`; additive/idempotent, applied twice on a fresh
  DB in verification. Target index includes `user_id`; no `read_at >= created_at`
  check (clock skew).
- **B2 — Runtime and producer.** Eight authenticated routes run no-store → auth →
  per-account budget. Memorial `ProcessNextDue` writes the inbox row and rolls the
  plan in one transaction; deleting an entry removes its reminders in the same
  transaction. A one-shot `cmd/memorialreminders` job runs hourly.
- **B3 — Ops and tests.** Cloud Scheduler hourly → Cloud Run Job; Secret Manager
  via `SECRETS_PROVIDER=gcp` (Cloud Run Job sets `CLOUD_RUN_JOB`), see
  `docs/development/memorial-reminders-job.md`. Repository on real Postgres,
  usecase month vectors (10 + DST), 42 E2E suites including both fail-fast startup
  paths and the real reminder binary.

## Open

- OKF knowledge page and physical-device push QA (Firebase/APNs) remain.
