# Tasks — notification

Version: 1.3
Last updated: 2026-12-09
Status: **implemented — pending merge** (2026-12-09): migration `0042`, domain/usecase/repository/handler/routes, `pkg/push` + FCM, memorial Phase 10 job. Remaining: OKF concept and physical-device QA.
Module: `notification`
Profile: `be`
Branch: `feat/notification-inbox` @ `e9b69d2` (base `main` after PR #67)

> See `changelog.md` in this folder for the version history of this spec.

## Status

| Item | Value |
|---|---|
| Overall | Implemented — pending merge (2026-12-09) |
| Spec | v1.3 |
| Profile | be |
| Design | design.md |
| A — static | pass: `go build`, `go vet`, `gofmt` (2026-12-09) |
| B — tests | pass: repository on Postgres, unit, 42 E2E suites |
| C — driven | migration 0042 applied twice on a fresh DB; job binary run on seeded Postgres |
| D — owner check | physical-device push QA still open (A-1) |
| E — e2e | `e2e/notification_e2e_test.go`, `e2e/memorial_reminder_job_e2e_test.go` |
| Branch / commit | `feat/notification-inbox` @ `e9b69d2` |
| Open | A-1, TD-1, TD-2, TD-4, TD-4b |
| Knowledge | — (write `docs/knowledge/features/notification.md` after the feature is checked) |

Verification method: `go build ./...`, `go vet ./...`, `go test -short ./...`; repository tests need
Docker Postgres (`go test ./services/appService/repository/`); E2E is
`go test ./services/appService/e2e/` (testcontainers, Docker). There is no linter config or CI in
this repo (CLAUDE.md), so A is build + vet. Physical-device push needs a Firebase project (A-1).

Every item carries the platform and type tags used by this repo: `[be][full]` — backend work is one
end-to-end item, there is no `[ui-first]` / `[integration]` split.

## Phase 0 — Contract (published 2026-12-09)

**Done outside this folder.** The eight operations in `requirements.md` ("Contract surface") are
published in `docs/specs/api/openapi.yaml` v4.2.0 and its `web/docs/public/openapi.yaml` copy
(byte-identical). The implementation phase reconciles the handlers with that contract; it does not
edit the contract to match the code (TD-3 resolved).

## Phase 1 — Domain and ports

- [x] [be][full] `domain/notification.go`: `Notification`, `NotificationType` (`memorial_reminder`),
  `Target`, `NotificationPage`, `NewNotification`, `NotificationRepository`,
  `NotificationWriter`, `NotificationDeleter`, `NotificationSettingsRepository`, sentinels
  `ErrNotificationNotFound`, `ErrInvalidNotification`, `ErrInvalidCursor`, `ErrInvalidLimit` —
  verify: (B) `TestNotificationLimits`, `TestCursorCodec`
- [x] [be][full] `domain/push_token.go`: `PushToken`, `PushTokenInput`, `PushTokenRepository`
  (`UpsertWithCap`, `DeleteByToken`, `ListActiveByUser`, `PruneInactiveSessions`) — verify: (B)
  compile + `TestPushTokenValidation`
- [x] [be][full] `usecase/mock_notification.go`: hand-written fakes for the ports, no database and
  no FCM — verify: (B) used by every usecase test
- [x] [be][full] `delivery/http/errors.go`: map the three new sentinels to `404
  NOTIFICATION_NOT_FOUND`, `400 INVALID_CURSOR`, `400 INVALID_LIMIT` — verify: (B)
  `TestNotificationErrorMapping`

## Phase 2 — Migration and schema

- [x] [be][full] `migrations/0042_notifications.sql`: `users.push_notifications_enabled`; tables
  `notifications` and `user_push_tokens`; `UNIQUE (user_id, idempotency_key)`, target-pair check,
  `target_date`-needs-target check, non-blank text checks, platform check, FK `session_id`; indexes
  `(user_id, created_at DESC, id DESC)`, partial unread, target, token user/session — verify: (C) migration applied twice on an
  empty and a seeded database, no error
- [x] [be][full] `migrations/README.md`: note the two tables, the unique key, the session binding,
  and that `type` has no DB enum — verify: review
- [x] [be][full] `docs/specs/db/erd.mmd` + regenerate `erd.svg`: `users 1—N notifications`, `users
  1—N user_push_tokens`, `user_sessions 1—N user_push_tokens`; add
  `users.push_notifications_enabled` — verify: `mmdc` renders the file

## Phase 3 — Repository

- [x] [be][full] `repository/postgres_notification_repository.go`: `ListPage` (month range + keyset
  `(created_at, id)`, `LIMIT limit+1`, no `OFFSET`), `NextOlderMonth`, `UnreadCount`, `MarkRead`
  (update then read the stored value), `MarkAllRead`, `GetForDispatch`, `GetSettings` — verify: (B)
  `TestListPage`, `TestKeysetPaging`, `TestUnreadCount`, `TestMarkReadIdempotent`
- [x] [be][full] `repository/notification_writer.go`: `InsertTx` (`ON CONFLICT (user_id,
  idempotency_key) DO NOTHING`, then select the existing id), `DeleteByTargetTx` — verify: (B)
  `TestInsertTxCreatedOnce`, `TestInsertTxRollback`, `TestInsertTxTargetDate`, `TestDeleteByTarget`
- [x] [be][full] `repository/postgres_push_token_repository.go`: `UpsertWithCap` in one transaction
  that locks the `users` row first, `DeleteByToken` scoped by user, `ListActiveByUser` joined to
  `user_sessions`, prune, settings update — verify: (B) `TestTokenUpsertMovesAccount`,
  `TestTokenCap`, `TestActiveTokensOnly`
- [x] [be][full] Repository tests on real Postgres (Docker): cross-account list/read/count/delete,
  foreign id → uniform empty/404, two concurrent inserts with the same key → one row, DST month
  buckets from `month-bucket.json` — verify: (B) `go test ./services/appService/repository/`

## Phase 4 — Usecase and HTTP delivery

- [x] [be][full] `usecase/notification_usecase.go`: `List`, `UnreadCount`, `MarkRead`,
  `MarkAllRead`, `GetSettings`, `UpdateSettings`, `RegisterToken`, `DeleteToken`; clock injected;
  cursor encode/decode; limit default/cap; three per-account budgets — verify: (B)
  `TestListEmpty`, `TestLimitCap`, `TestInvalidCursor`, `TestMarkAll`, `TestSettings`
- [x] [be][full] `delivery/http/notification_handler.go`: eight handlers, `DecodeJSONBodyStrict`,
  query parsing, envelope (`no-store` comes from the route wrapper); token delete reads the body,
  never the URL — verify: (B)
  `TestNotificationHandlerTable` with one success and every failure branch per route
- [x] [be][full] `cmd/notification_routes.go` + `cmd/main.go`: mount each route as no-store
  (outermost) → auth → rate limit; build repos and usecase — verify: (A/B)
  `cmd/notification_routes_test.go` asserts the middleware chain, that every route rejects a missing
  token, and that a 401 and a 429 carry `Cache-Control: no-store`
- [x] [be][full] `config/config.go`, `config.dev.yaml`: `NotificationConfig` with the keys in
  `design.md`; `Validate()` reports every error together — verify: (B) `config_test.go` invalid
  page/max/timeout/push cases
- [x] [be][full] Implement AC18 (mark-all covers every unread notification, including months not
  loaded) and AC20 (opening the list does not mark read) per the 2026-12-09 decisions — verify: (B)
  `TestMarkAllAllMonths`, `TestListDoesNotMarkRead`

## Phase 5 — `pkg/push` and FCM

- [x] [be][full] `pkg/push/push.go`: `Sender`, `Message`, `Result`, `Config`, `Register`/`New`,
  `ErrInvalidToken`, `ErrTransient`, `ErrPushDisabled`; no concrete vendor import — verify: (A/B)
  `TestRegistry`, `TestNoop`
- [x] [be][full] `pkg/push/fcm/fcm.go`: HTTP v1 `messages:send`, ADC with the
  `firebase.messaging` scope, `Connect(ctx)` (no network in the constructor), project id and
  timeout, classify `UNREGISTERED`/`INVALID_ARGUMENT` vs transient — verify: (B)
  `TestFCMSendRequest`, `TestFCMSendInvalidToken`, `TestFCMSendTransient`, `TestFCMTimeout`
- [x] [be][full] `cmd/main.go`: blank-import the driver, build the sender, `Connect` fail-fast when
  `notification.push.enabled`, no-op + one log line when off — verify: (C) service starts in dev
  with push off and with a fake enabled config

## Phase 6 — Dispatch and producer integration

- [x] [be][full] `usecase/notification_dispatch_usecase.go`: `Dispatch` loads notification + user +
  active tokens; skips when the account switch is off or no token; one send per token; invalid
  token delete; transient keep; no retry; aggregate result; no PII logs — verify: (B)
  `TestDispatchSkips`, `TestDispatchContinues`, `TestDispatchInvalidToken`, `TestDispatchNoPII`
- [x] [be][full] Producer contract: `InsertTx` is the only producer write and never calls the
  sender; the caller invokes `Dispatch` only after commit — verify: (B) `TestInsertTxDoesNotSend`,
  `TestDispatchOnlyAfterCommit` with a fake tx/sender
- [x] [be][full] Memorial integration (memorial Phase 10, uses this module): `ProcessNextDue` calls
  `InsertTx` in the same tx with key `memorial:<id>:<YYYY-MM-DD>`, then `Dispatch` after commit;
  `Delete` calls `DeleteByTargetTx` in the same tx — verify: (B/C) `TestJobTwoRunsOneRow`,
  `TestDeleteRemovesReminders`; the job items themselves stay in memorial `tasks.md` Phase 10
- [x] [be][full] Metrics/logs per `design.md` ("Observability") — verify: (B) capture logger asserts
  no `title`, `body`, name, note or full token

## Phase 7 — Verification, docs and device QA

- [x] [be][full] `e2e/notification_e2e_test.go`: real binary + Postgres — list/read/settings/token
  flow, foreign account gets 401/404, second run of the producer gets one row — verify: (C) `go test
  ./services/appService/e2e/`
- [x] [be][full] Run the product vector `docs/product/notification/rules/month-bucket.json` from the
  repo root (read the file, never copy) — verify: (B) `notification_month_test.go`
- [ ] [be][full] `docs/knowledge/features/notification.md` after the code is checked (OKF writer) —
  verify: review
- [ ] [be][full] Physical-device QA: iOS and Android push, permission denied, deep link, sign-out —
  verify: (D) owner; **blocked by A-1** (Firebase project + APNs key)
- [x] [be][full] Verify AC18/AC20 and the no-retention rule against the 2026-12-09 decisions; keep
  TD-2 open for a future policy — verify: (B) the two tests above + `TestReadDoesNotDelete`
- [x] [be][full] Contract reconciliation: handlers and clients match the published v4.2.0
  operations (409 `PUSH_TOKEN_CONFLICT`) — verify: contract parse + handler/contract tests

## Deferred (not blocking this feature)

- Push worker/queue with retries and dead-lettering — TD-1; revisit when a run exceeds ~10k sends or
  failures become user-visible (ADR-0001).
- Age-based retention and a cleanup job — not in v1 (Q-2 confirmed 2026-12-09); TD-2 tracks a future policy.
- Notification types other than `memorial_reminder` — each producer's product spec.
- Rich push, grouping, per-type preferences, quiet hours, digests.
- A back-office notification composer.
- Browser push on the website.
