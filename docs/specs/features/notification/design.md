# Design — notification

Version: 1.3
Last updated: 2026-12-09
Status: **implemented — pending merge** (2026-12-09). Code in `services/appService/`, `pkg/push{,/fcm}`, `cmd/memorialreminders`; contract v4.2.0.
Module: `notification`
Code: `services/appService/{domain,usecase,repository,delivery/http}`, `pkg/push{,/fcm}`, `cmd/memorialreminders`
Product spec: `docs/product/notification/product.md` @ v1.1
Contract: `docs/specs/api/openapi.yaml` @ v4.2.0 — 409 `PUSH_TOKEN_CONFLICT` published 2026-12-09. This design names them by `operationId` and does not repeat their published shape.

> See `changelog.md` in this folder for the version history of this spec.

## Overview

A new `notification` module in `appService` owns the inbox, the read state, the account push
switch and the device push addresses. A new `pkg/push` package defines the provider-agnostic sender;
`pkg/push/fcm` implements FCM HTTP v1 with Application Default Credentials. The module exposes one
internal write contract (`InsertTx`, `DeleteByTargetTx`) for producers and one internal dispatch
contract (`Dispatch`) called after a producer commits. The HTTP surface is read-mostly: list,
unread count, mark one/all read, notification settings, register/delete a push token. The memorial
reminder job is the first producer; it writes the notification inside its existing transaction and
pushes after commit (memorial AC40–AC45). No table, route or package exists today.

## Constraints

| # | Constraint | How it is checked |
|---|---|---|
| C-1 | Layer direction: `delivery/http` → `usecase` → `domain` ← `repository`; `domain` imports no SQL, HTTP or FCM package | import review; `go list -deps` / `go vet`; the repository implements domain ports |
| C-2 | `pkg/push` follows the repo's provider-agnostic interface + registry pattern; only `pkg/push/fcm` imports the Google/FCM client | code review; `grep` shows no FCM import outside `pkg/push` |
| C-3 | Constructors do not open network connections; `pkg/push/fcm` gets credentials only in `Connect(ctx)` | startup test with a fake credential source; code review |
| C-4 | Every HTTP route is wrapped `no-store` (outermost, so 401/429 carry it too) → auth (token check + active session) → per-account rate limit → handler, and reads `user_id`/`sid` from the token | route wiring test, like `cmd/profile_routes.go`, including a 401 and a 429 response header |
| C-5 | Migration `0042` is forward-only and idempotent (`IF NOT EXISTS`), additive only | migration review; run twice on an empty and a seeded database |
| C-6 | No `title`, `body`, relative name/note, full push token or FCM payload in logs, metrics, traces or errors | unit test with a capture logger; review of every log call |
| C-7 | The contract is published at v4.2.0 by the Tech Lead in a separate change; this feature implements it | handlers match the published contract; `git diff docs/specs/api/openapi.yaml` is empty in the code change |
| C-8 | Push is best-effort and never inside the producer's transaction | code review of `InsertTx`; a fake sender asserts no send before commit |
| C-9 | A page is one calendar month in `users.timezone`, newest first, keyset by `(created_at, id)`; no `OFFSET` | repository tests; `EXPLAIN` shows the `(user_id, created_at DESC, id DESC)` index |
| C-10 | No account id is accepted from a path, query or body; a foreign notification returns the same 404 as a missing one | handler tests for every route; cross-account repository tests |

## Components

| Path | Component | Responsibility | Status |
|---|---|---|---|
| `services/appService/domain/notification.go` | `Notification`, `NotificationType`, `Target`, `NotificationPage`, `NewNotification`, `NotificationRepository`, `NotificationWriter`, `NotificationDeleter`, `NotificationSettingsRepository`; sentinel errors `ErrNotificationNotFound`, `ErrInvalidNotification`, `ErrInvalidCursor`, `ErrInvalidLimit` | Domain types and ports; no SQL/HTTP/FCM imports | new |
| `services/appService/domain/push_token.go` | `PushToken`, `PushTokenInput`, `PushTokenRepository` | Device address types and port | new |
| `services/appService/domain/errors.go` | map the new sentinels to HTTP errors | Shared error contract | modified |
| `services/appService/usecase/notification_usecase.go` | `List`, `UnreadCount`, `MarkRead`, `MarkAllRead`, `GetSettings`, `UpdateSettings`, `RegisterToken`, `DeleteToken` | Read/state/settings/token rules; clock injected; cursor encode/decode | new |
| `services/appService/usecase/notification_dispatch_usecase.go` | `Dispatch(ctx, notificationID)` | Load a committed notification + user + active tokens; send best-effort; prune invalid tokens; metrics/logs | new |
| `services/appService/usecase/mock_notification.go` | hand-written fakes for the unit tests | No database, no FCM | new |
| `services/appService/repository/postgres_notification_repository.go` | `ListPage`, `UnreadCount`, `MarkRead`, `MarkAllRead`, `GetForDispatch`, `GetSettings` | SQL, month boundaries, keyset, `user_id` scoping, partial unread index | new |
| `services/appService/repository/notification_writer.go` | `NotificationWriter.InsertTx`, `DeleteByTargetTx` | Tx-aware insert (`ON CONFLICT DO NOTHING`), target delete; shares the caller's `*sql.Tx` | new |
| `services/appService/repository/postgres_push_token_repository.go` | `Upsert`, `DeleteByToken`, `ListActiveByUser`, `PruneInactiveSessions`, `UpdateSettings` | Token lifecycle, cap eviction, session join, prune | new |
| `services/appService/delivery/http/notification_handler.go` | eight handlers, strict JSON decode, query parsing, envelope | HTTP surface; no business rule beyond shape/validation | new |
| `services/appService/delivery/http/errors.go` | `ErrNotificationNotFound` → 404, `ErrInvalidCursor` → 400, `ErrInvalidLimit` → 400 | Error mapping | modified |
| `services/appService/cmd/notification_routes.go` | `registerNotificationRoutes` with auth → rate limit → no-store | Wiring that a test can assert | new |
| `services/appService/cmd/main.go` | build repos/usecases/sender; register routes; pass the dispatcher to the memorial job wiring | Composition root | modified |
| `services/appService/config/config.go`, `config.dev.yaml` | `NotificationConfig` with page, rate limit, token cap, push; `Validate()` | Config, all errors reported together | modified |
| `pkg/push/push.go` | `Sender`, `Message`, `Result`, `Config`, `Register`/`New`, `ErrPushDisabled`, `ErrInvalidToken`, `ErrTransient` | Provider-agnostic push interface | new |
| `pkg/push/fcm/fcm.go` | FCM HTTP v1 sender; ADC token source; error classification | FCM driver, registered in `init()` | new |
| `migrations/0042_notifications.sql` | `notifications`, `user_push_tokens`, `users.push_notifications_enabled`; indexes and checks | Schema | new |
| `migrations/README.md` | note the new tables, the unique key and the session binding | Migration index | modified |
| `docs/specs/db/erd.mmd`, `erd.svg` | new entities and relationships | Schema picture | modified |
| `docs/specs/api/openapi.yaml` | **not edited here** | Published contract v4.2.0 (Tech Lead) | published |
| `go.mod`, `go.sum` | `golang.org/x/oauth2` becomes direct if the FCM driver imports it; `google.golang.org/api` already direct | Dependencies | modified |

## Schema (migration `0042_notifications.sql`)

```sql
-- Additive and idempotent. No backfill: no notification exists before this feature.
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS push_notifications_enabled BOOLEAN NOT NULL DEFAULT true;

CREATE TABLE IF NOT EXISTS notifications (
    id              BIGSERIAL PRIMARY KEY,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type            VARCHAR(32) NOT NULL,
    title           VARCHAR(120) NOT NULL,
    body            VARCHAR(500) NOT NULL,
    target_type     VARCHAR(32),
    target_id       BIGINT,
    target_date     DATE,
    idempotency_key VARCHAR(200) NOT NULL,
    read_at         TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT notifications_user_idempotency_key UNIQUE (user_id, idempotency_key),
    CONSTRAINT notifications_target_pair CHECK ((target_type IS NULL) = (target_id IS NULL)),
    CONSTRAINT notifications_target_date_needs_target CHECK (target_date IS NULL OR target_type IS NOT NULL),
    CONSTRAINT notifications_title_not_blank CHECK (btrim(title) <> ''),
    CONSTRAINT notifications_body_not_blank CHECK (btrim(body) <> '')
);

CREATE INDEX IF NOT EXISTS idx_notifications_user_created
    ON notifications (user_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_notifications_user_unread
    ON notifications (user_id, created_at DESC) WHERE read_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_notifications_user_target
    ON notifications (user_id, target_type, target_id);

CREATE TABLE IF NOT EXISTS user_push_tokens (
    id           BIGSERIAL PRIMARY KEY,
    user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token        VARCHAR(512) NOT NULL,
    session_id   VARCHAR(64) NOT NULL REFERENCES user_sessions(session_id) ON DELETE CASCADE,
    platform     VARCHAR(16) NOT NULL,
    device_name  VARCHAR(128),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT user_push_tokens_token_key UNIQUE (token),
    CONSTRAINT user_push_tokens_platform_check CHECK (platform IN ('ios', 'android'))
);

CREATE INDEX IF NOT EXISTS idx_user_push_tokens_user
    ON user_push_tokens (user_id, last_seen_at DESC);
CREATE INDEX IF NOT EXISTS idx_user_push_tokens_session
    ON user_push_tokens (session_id);
```

`type` has no database `CHECK`: a new type is a product-spec change, not a migration (BR-NTF-09).
`title`/`body` are `NOT NULL` and non-blank; the producer always supplies the copy. `target_date` is
the date the notification is about (the anniversary date for a memorial reminder); it may be null
only when there is no target. `read_at` is the only mutable field after insert. There is **no foreign key on `target_id`**: the target is
polymorphic, so the producer must call `DeleteByTargetTx` in its own transaction; an orphan row is a
producer bug, covered by AC40/AC57. `user_push_tokens.token` is globally unique: one FCM address belongs
to one app install; registering it to another account moves the row (AC28). `session_id` is a real
FK because `user_sessions.session_id` is `UNIQUE NOT NULL` (migration `0001`); it is the session the
address was registered under, not the device fingerprint, because the app cannot name its
`user_devices` row while the access token already carries `sid`.

## Request flow — simple reads

```
GET /v1/notifications/unread-count
  └─ authMiddleware.AuthenticateFunc  (401; userID from claims)
       └─ UserRateLimit (notification.rate_limit.read)
            └─ NotificationHandler.UnreadCount
                 └─ NotificationUsecase.UnreadCount → NotificationRepository.UnreadCount
                      └─ SELECT count(*) FROM notifications WHERE user_id=$1 AND read_at IS NULL
```

`GET /v1/users/me/notification-settings` is the same shape with
`SELECT push_notifications_enabled FROM users WHERE id=$1`. `POST /v1/notifications/{id}/read` and
`read-all` are in the Step-by-step Flow because they have a state change.

## Step-by-step Flow — List the inbox (`GET /v1/notifications`)

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant M as authMiddleware
    participant L as UserRateLimit
    participant H as NotificationHandler
    participant U as NotificationUsecase
    participant R as NotificationRepository
    participant DB as Postgres

    C->>M: GET /v1/notifications?limit&cursor
    alt no valid access token
        M--xC: 401 UNAUTHORIZED
    end
    M->>L: userID from claims
    alt over read budget
        L--xC: 429 RATE_LIMITED + Retry-After
    end
    L->>H: request
    H->>H: parse limit, cursor (Step L-3)
    alt invalid limit or cursor
        H--xC: 400 INVALID_LIMIT / INVALID_CURSOR
    end
    H->>U: List(ctx, userID, limit, cursor)
    U->>R: UserTimezone(ctx, userID)
    R->>DB: SELECT timezone FROM users WHERE id=$1
    U->>U: decode cursor or choose newest month (Step L-5)
    U->>R: ListPage(ctx, userID, month, after, limit)
    R->>DB: SELECT ... WHERE user_id=$1 AND created_at in month AND keyset ORDER BY created_at DESC, id DESC LIMIT limit+1
    R-->>U: rows
    U->>U: build page, next_cursor, has_more (Step L-7)
    U-->>H: NotificationPage
    H-->>C: 200 envelope + Cache-Control: no-store
```

Step L-1 — Authenticate and authorise (middleware)
- Trigger: request to `GET /v1/notifications`.
- Pre-condition: `Authorization: Bearer <access token>`.
- Call: `authMiddleware.AuthenticateFunc`, then `activeSession` (session not revoked or expired), then
  `UserRateLimit` keyed by the token's user.
- Success → handler; failure (missing/expired/wrong token) → `401 UNAUTHORIZED`; over budget →
  `429 RATE_LIMITED` with `Retry-After`.
  Signal: log `notification.list` with `user_id`, no query text.

Step L-2 — Parse the query (`NotificationHandler`)
- Trigger: handler runs.
- Call: `limit` (default `notification.page_size`; cap `max_page_size`; non-positive/non-integer →
  `ErrInvalidLimit`), `cursor` (empty or ≤512 characters; otherwise `ErrInvalidCursor`).
- Success → usecase; failure → `400` with `details.field`.
  Signal: none (validation error is returned to the client).

Step L-3 — Load the account time zone (`NotificationUsecase` → repository)
- Call: `SELECT timezone FROM users WHERE id = $1`; a missing row is `401` (the account is gone
  between auth and this read).
- Success → `time.LoadLocation`; failure (DB) → `500 INTERNAL_ERROR`.
  Signal: error log with `user_id`, error class only.

Step L-4 — Choose the page month (`NotificationUsecase`)
- No cursor: query the newest notification's `created_at`; no row → empty page (`month: null`).
  Convert it to `users.timezone`, take the local month start/end, convert back to UTC.
- Cursor: decode `{v, month, created_at, id}`; validate `month` matches `created_at` in the zone
  (otherwise `ErrInvalidCursor`). A cursor issued before the account changed time zone may no longer
  match; it is rejected the same way, so the client reloads from the first page.
- Success → repository query; failure (invalid cursor) → `400 INVALID_CURSOR`.
  Signal: none.

Step L-5 — Read the page (`NotificationRepository`)
- Call: `SELECT ... WHERE user_id=$1 AND created_at >= $month_start AND created_at < $month_end
  [AND (created_at, id) < ($after_created_at, $after_id)] ORDER BY created_at DESC, id DESC
  LIMIT $limit + 1`.
- Success (rows ≤ limit) → check older months with one `EXISTS`; success (rows = limit+1) → trim the
  extra row, `has_more = true`, next cursor stays in the month. When the cursor's month is now empty
  (its notifications were deleted), treat it as exhausted and continue with the next older month;
  never return an empty page while an older notification exists.
- Failure (DB) → `500 INTERNAL_ERROR`; no partial page.
  Signal: `notification.list.page` with `user_id`, `month`, `count`, `has_more`.

Step L-6 — Compute `next_cursor` (`NotificationUsecase`)
- Same month has more → cursor of the last returned row.
- Month exhausted and an older notification exists → query `MAX(created_at)` below the month start,
  derive the older month and emit a cursor that starts that month (`created_at = null, id = 0`).
- No older → `has_more = false`, `next_cursor = null`.
- Success → response; failure (DB) → `500`.
  Signal: none beyond L-5.

Step L-7 — Respond (`NotificationHandler`)
- Call: envelope `{success:true, data:{items, month, has_more, next_cursor}}`; `items` is `[]` when
  empty; `Cache-Control: no-store`.
- Failure (unmapped) → `500 INTERNAL_ERROR` with no internal text.
  Signal: request id + `user_id`.

## Step-by-step Flow — Mark one / all read (`POST /v1/notifications/{id}/read`, `POST /v1/notifications/read-all`)

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant M as authMiddleware
    participant H as NotificationHandler
    participant U as NotificationUsecase
    participant R as NotificationRepository
    participant DB as Postgres

    C->>M: POST /v1/notifications/{id}/read
    M->>H: userID from token
    H->>U: MarkRead(ctx, userID, id)
    U->>R: MarkRead(ctx, userID, id, now)
    R->>DB: UPDATE notifications SET read_at=$3 WHERE id=$1 AND user_id=$2 AND read_at IS NULL RETURNING read_at
    alt updated
        R-->>U: read_at
    else no row
        R->>DB: SELECT read_at FROM notifications WHERE id=$1 AND user_id=$2
        alt found, already read
            R-->>U: stored read_at
        else missing or foreign
            R-->>U: ErrNotificationNotFound
        end
    end
    U-->>H: result
    H-->>C: 200 {id, read_at} or 404 NOTIFICATION_NOT_FOUND
```

Step R-1 — Authenticate and parse (`middleware` + handler)
- Call: auth; `{id}` must parse as a positive `int64` (otherwise `ErrNotificationNotFound`).
- Failure → `401` or `404`; no row is read.
  Signal: none for a bad id.

Step R-2 — Update (`NotificationRepository.MarkRead`)
- Call: one `UPDATE ... WHERE id=$1 AND user_id=$2 AND read_at IS NULL RETURNING read_at`.
- Success (row) → return the server's `read_at`.
- No row → `SELECT read_at ... WHERE id=$1 AND user_id=$2`; found → return the stored value
  (idempotent); missing or foreign → `ErrNotificationNotFound` (uniform 404).
- Failure (DB) → `500`; nothing changed.
  Grouped with: the `UPDATE` and the follow-up `SELECT` are separate statements; the route has no
  other write, so no explicit transaction is needed.
  Signal: `notification.read` with `user_id`, `notification_id`, `changed` (bool), never text.

Step R-3 — Mark all (`MarkAllRead`)
- Call: `UPDATE notifications SET read_at=$2 WHERE user_id=$1 AND read_at IS NULL`; `RowsAffected`
  is `updated`.
- Success → `{updated: n}` (0 is valid); failure (DB) → `500`.
  Grouped with: one statement, atomic.
  Signal: `notification.read_all` with `user_id`, `updated`.

## Step-by-step Flow — Register / remove a push address

```mermaid
sequenceDiagram
    autonumber
    participant A as App
    participant M as authMiddleware
    participant H as NotificationHandler
    participant U as NotificationUsecase
    participant R as PushTokenRepository
    participant DB as Postgres

    A->>M: PUT /v1/users/me/push-tokens {token, platform}
    M->>H: userID, sid from claims
    H->>U: RegisterToken(ctx, userID, sid, input)
    U->>U: validate token/platform/device_name
    U->>R: UpsertWithCap(ctx, ...)
    rect rgb(235, 240, 255)
        Note over R,DB: one transaction
        R->>DB: INSERT ... ON CONFLICT (token) DO UPDATE SET user_id, session_id, last_seen_at
        R->>DB: DELETE oldest rows for user OFFSET max_tokens_per_user
        R->>DB: COMMIT
    end
    R-->>U: stored
    U-->>H: ok
    H-->>A: 200 {registered:true}
    A->>M: DELETE /v1/users/me/push-tokens {token}
    M->>H: userID
    H->>U: DeleteToken(ctx, userID, token)
    U->>R: DeleteByToken(ctx, userID, token)
    R->>DB: DELETE WHERE user_id=$1 AND token=$2
    H-->>A: 200 {deleted:true|false}
```

Step T-1 — Register (`NotificationHandler` + `NotificationUsecase`)
- Trigger: `PUT /v1/users/me/push-tokens`.
- Call: strict JSON decode; validate `token` 1–512, `platform` `ios`/`android`, `device_name` ≤128;
  `user_id` and `sid` from the verified token.
- Success → repository; failure (shape) → `400 VALIDATION_ERROR` with the field.
  Signal: `notification.token.register` with `user_id`, `platform`, token row id (never the token).

Step T-2 — Upsert and cap (`PushTokenRepository`)
- Call: one transaction — `SELECT id FROM users WHERE id = $1 FOR UPDATE` (serializes the cap for
  this account), then — if the token already belongs to another account whose session is still
  active — abort with `ErrPushTokenConflict` (AC28b); otherwise `INSERT ... ON CONFLICT (token) DO UPDATE SET user_id=EXCLUDED.user_id,
  session_id=EXCLUDED.session_id, platform=EXCLUDED.platform, device_name=EXCLUDED.device_name,
  last_seen_at=now()`; then `DELETE ... WHERE id IN (SELECT id ... WHERE user_id=$1 ORDER BY
  last_seen_at DESC, id DESC OFFSET $max)`.
- Success → commit; failure → rollback, `500`.
  Grouped with: the lock and both statements in one transaction, so two concurrent registrations of
  the same account cannot both pass the cap check and leave more than `max` rows.
  Signal: `notification.token.cap_evicted` with `user_id`, `count` when the delete removes rows.

Step T-3 — Delete (`DeleteToken`)
- Call: `DELETE FROM user_push_tokens WHERE user_id=$1 AND token=$2`; return `deleted = rows > 0`.
- Success → `200` (`false` is a valid idempotent result); failure → `500`.
  Signal: `notification.token.delete` with `user_id`, `deleted`.
- Note: the token never appears in the URL; a `DELETE` body is read once, strictly, and never
  logged.

Step T-4 — Sign-out (`POST /v1/auth/logout`, existing)
- The app calls T-3 before sign-out. The server revokes the session (existing login code). Dispatch
  selects tokens joined to active sessions (Step D-2), so a missed T-3 still stops push.
  Signal: none added to login; the dispatcher prunes revoked/expired tokens (Step D-6).

## Step-by-step Flow — Account push switch

Step S-1 — Read (`GET /v1/users/me/notification-settings`)
- Call: `SELECT push_notifications_enabled FROM users WHERE id=$1`; `404` is impossible for a
  signed-in user; missing row → `401`.
- Success → `{push_enabled}`; failure → `500`.
  Signal: none.

Step S-2 — Update (`PATCH /v1/users/me/notification-settings`)
- Call: strict JSON, `push_enabled` must be a boolean; `UPDATE users SET push_notifications_enabled=$2
  WHERE id=$1 RETURNING push_notifications_enabled`.
- Success → `200` with the stored value; missing/unknown key → `400 VALIDATION_ERROR`; DB → `500`.
  Grouped with: one statement.
  Signal: `notification.settings.update` with `user_id`, `push_enabled`.

Step S-3 — Effect
- `Dispatch` reads the flag with the notification + user (Step D-2) and skips every send when it is
  false; it never filters the inbox or the unread count (BR-NTF-04, AC25).
  Signal: `notification.push` with `result = "skipped_account_switch"`.

## Step-by-step Flow — Producer write and post-commit dispatch

```mermaid
sequenceDiagram
    autonumber
    participant P as Producer (memorial job)
    participant W as NotificationWriter
    participant DB as Postgres
    participant D as Dispatcher
    participant F as pkg/push/fcm

    P->>DB: BEGIN (producer's transaction)
    P->>W: InsertTx(ctx, tx, n)
    W->>DB: INSERT ... ON CONFLICT (user_id, idempotency_key) DO NOTHING RETURNING id, created_at
    alt inserted
        W-->>P: id, created=true
    else conflict
        W->>DB: SELECT id, created_at WHERE user_id=$1 AND idempotency_key=$2
        W-->>P: existing id, created=false
    end
    P->>DB: UPDATE the producer's own rows (memorial plan roll)
    P->>DB: COMMIT
    alt commit failed
        P-->>P: rollback, no notification, no push
    else created = true
        P->>D: Dispatch(ctx, notificationID)
        D->>DB: load notification + user + active tokens
        loop each active token
            D->>F: Send(message)
            alt invalid token
                F-->>D: UNREGISTERED / INVALID_ARGUMENT
                D->>DB: DELETE that token row
            else sent or transient failure
                F-->>D: result
            end
        end
    else created = false
        P-->>P: skip push (already sent by the earlier run)
    end
```

Step P-1 — Build the notification (`producer`)
- Trigger: the producer's business event (memorial: a due entry that should deliver).
- Call: `domain.NewNotification{UserID, Type, Title, Body, TargetType, TargetID, TargetDate,
  IdempotencyKey}`. The producer validates its own copy and key; `InsertTx` validates the generic
  limits. The producer is responsible for passing the **owner** of the target as `UserID`:
  `InsertTx` does not read the target and must never be given a user chosen by a client.
- Success → P-2; failure (`ErrInvalidNotification`) → producer logs its ids and rolls back.
  Signal: producer's own; no text.

Step P-2 — Insert inside the transaction (`NotificationWriter.InsertTx`)
- Call: `INSERT INTO notifications (...) VALUES (...) ON CONFLICT (user_id, idempotency_key) DO
  NOTHING RETURNING id, created_at`.
- Success (row) → return id, `created = true`; no row → `SELECT id, created_at ...` for the
  existing row, return `created = false` (never update it).
- Failure (constraint other than the unique key, DB) → return the error; the producer rolls back.
- Grouped with: the caller's transaction; this method never begins/commits.
  Signal: `notification.created` with `user_id`, `notification_id`, `type`, `created` (no title/body).

Step P-3 — Commit (`producer`)
- The producer's existing transaction commits (memorial plan roll included).
- Success and `created = true` → P-4; success and `created = false` → no push; failure → rollback,
  no push.
  Signal: the producer's existing transaction log.

Step P-4 — Dispatch after commit (`NotificationUsecase.Dispatch`)
- Call: `Dispatch(ctx, notificationID)`; the lock is released and the row is visible to other
  connections before the call.
- Success → D-1; failure to load the row (deleted between commit and dispatch) → log and stop; no
  error to the producer.
  Signal: `notification.push.start` with `notification_id`, `user_id`.

Step D-1 — Load the notification and the switch (`NotificationRepository.GetForDispatch`)
- Call: one query joining `notifications` and `users` on `user_id`, selecting `id`, `type`, `title`,
  `body`, `target_type`, `target_id`, `target_date`, `push_notifications_enabled`.
- Success → D-2; failure (DB) → log, return an error the producer only logs; the inbox row stays.
  Signal: `notification.push.load_failed` with `notification_id`, error class.

Step D-2 — Load active tokens (`PushTokenRepository.ListActiveByUser`)
- Call: `SELECT t.id, t.token, t.platform FROM user_push_tokens t JOIN user_sessions s ON
  s.session_id = t.session_id AND s.user_id = t.user_id WHERE t.user_id = $1 AND s.is_revoked =
  false AND s.expires_at > now() ORDER BY t.id`.
- Success (possibly zero rows) → D-3; failure → same as D-1.
  Signal: `notification.push.tokens` with `user_id`, `count`.

Step D-3 — Account switch / no token (`Dispatch`)
- If `push_notifications_enabled = false` → return nil, count `skipped_account_switch`.
- If zero tokens → return nil, count `skipped_no_token`.
- No error, no inbox change.
  Signal: `notification.push` with `result`, `notification_id`, `user_id`.

Step D-4 — Send to each token (`pkg/push/fcm`)
- Call: `Sender.Send(ctx, Message{Token, Title, Body, Data})` with `Data = {notification_id, type,
  target_type, target_id, target_date}`; one call per token, sequential or a bounded small parallel
  group.
- Success → count `sent`; failure (transient) → count `failed`, continue.
- Failure (invalid token) → D-5.
  Signal: `notification.push.token` with `notification_id`, `user_id`, `token_id`, `result`,
  `error_code`, `latency_ms`; never the token or text.

Step D-5 — Prune an invalid token (`PushTokenRepository.DeleteByTokenID`)
- Call: `DELETE FROM user_push_tokens WHERE id = $1 AND user_id = $2` for `UNREGISTERED` or a
  token-attributed `INVALID_ARGUMENT`. A 400 caused by the payload (not the token) is a
  producer/configuration bug: keep the token and return `ErrTransient`-class handling instead.
- Success → continue; failure (DB) → log, continue (the next dispatch prunes again).
  Signal: `notification.push.token_deleted` with `token_id`, `user_id`, `error_code`.

Step D-6 — Prune inactive sessions (`PushTokenRepository.PruneInactiveSessions`)
- Call: delete tokens whose `session_id` is revoked or expired (the exact delete is optional per
  dispatch; keep it off the hot path if it costs a scan).
- Success → next token; failure → log only.
  Signal: `notification.push.pruned` with `count`, no user text.

Step D-7 — Return (`Dispatch`)
- Return nil after all tokens have a result; the producer logs the aggregate and continues.
- A repeated dispatch may send again; it never creates an inbox row (AC49).
  Signal: `notification.push.done` with `sent`, `failed`, `skipped`.

## Step-by-step Flow — Memorial Phase 10 integration

The memorial job's own steps are in `docs/specs/features/memorial/design.md` (J-1…J-8) and are not
repeated here. This section fixes the boundary this feature implements.

```mermaid
sequenceDiagram
    autonumber
    participant J as MemorialReminderJob
    participant S as MemorialReminderStore
    participant W as NotificationWriter
    participant DB as Postgres
    participant D as Dispatcher

    J->>S: ProcessNextDue (J-3)
    S->>DB: BEGIN, claim entry FOR UPDATE SKIP LOCKED
    J->>J: ShouldDeliver (J-4)
    S->>W: InsertTx(tx, memorial reminder) (J-5)
    W->>DB: INSERT ... ON CONFLICT DO NOTHING RETURNING id
    S->>DB: UPDATE memorials SET next_reminder_at, next_anniversary_date
    S->>DB: COMMIT (J-6)
    alt created
        J->>D: Dispatch(ctx, notificationID) (J-7)
    else conflict or late skip
        J->>J: no push
    end
```

Step J-5 — Insert in the job's transaction
- Owner: memorial `ProcessNextDue`, using `NotificationWriter.InsertTx` from this feature.
- Key: `memorial:<memorial_id>:<next_anniversary_date YYYY-MM-DD>`.
- Payload: `type = memorial_reminder`, `target_type = memorial`, `target_id = memorial_id`,
  `target_date = next_anniversary_date`, `title = "Sổ giỗ"`, `body` from product §3.1.1 by `DaysLeft`
  at send time and relationship.
- Success → plan roll in the same tx; conflict → `created = false`, still roll; failure → rollback
  that entry.
  Signal: `notification.created` (from P-2), plus the job's own counters.

Step J-7 — Push after commit
- Owner: memorial job; implementation `NotificationUsecase.Dispatch`. The composition root supplies
  a one-method adapter that satisfies memorial's `ReminderPusher.Push(ctx, notificationID) error`
  by calling `Dispatch`; no memorial package imports the notification usecase.
- Only `created = true`; failure is logged and counted, never retried in v1, never changes the
  plan (memorial AC43).
  Signal: `notification.push.done`; memorial's `sent`/`failed` counters.

Step X — Delete a memorial's notifications
- Owner: memorial `Delete`, inside its transaction, calling `DeleteByTargetTx(ctx, tx, userID,
  "memorial", memorialID)`.
- Success → the delete commits with the entry; failure → the whole delete rolls back (memorial
  AC22). A push already delivered keeps its target; after the delete, the client's target read is
  404 and its mark-read for the removed notification is 404, both handled by the client (product
  FR-NTF-003).
  Signal: `notification.deleted_by_target` with `user_id`, `target_type`, `target_id`, `count`.

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant H as MemorialHandler
    participant U as MemorialUsecase
    participant R as MemorialRepository
    participant W as NotificationWriter
    participant DB as Postgres

    C->>H: DELETE /v1/memorials/{id}
    H->>U: Delete(ctx, userID, id)
    U->>R: Delete(ctx, userID, id)
    R->>DB: BEGIN
    R->>DB: DELETE FROM memorials WHERE id=$1 AND user_id=$2 RETURNING id
    alt row deleted
        R->>W: DeleteByTargetTx(tx, userID, "memorial", id)
        W->>DB: DELETE FROM notifications WHERE user_id=$1 AND target_type='memorial' AND target_id=$2
        R->>DB: COMMIT
        H-->>C: 200 {success:true}
    else missing or foreign
        R-->>U: ErrMemorialNotFound
        H-->>C: 404 MEMORIAL_NOT_FOUND
    end
```

## State machine — read state

```mermaid
stateDiagram-v2
    [*] --> Unread: producer inserts
    Unread --> Read: MarkRead (AC15)
    Unread --> Read: MarkAllRead (AC18)
    Read --> Read: MarkRead again (AC16)
    Read --> [*]: target deleted / account deleted
    Unread --> [*]: target deleted / account deleted
```

| State | Allowed actions | Limits | Exit |
|---|---|---|---|
| Unread (`read_at IS NULL`) | mark one read, mark all read, list, count | none | Read, or deleted with target/account |
| Read (`read_at NOT NULL`) | list, count (not counted), mark read again (no-op) | none | deleted with target/account |

No un-read action exists in v1; a notification is never deleted by reading (AC19). There is no
age-based deletion in v1 (Q-2 confirmed 2026-12-09); a future retention policy is tracked by TD-2.

## Error mapping

| Source error | Code | Result | Message key |
|---|---|---|---|
| Missing/expired/wrong token | `UNAUTHORIZED` | `401` | client-owned |
| `limit` not a positive integer | `INVALID_LIMIT` | `400`, `details.field = "limit"` | client-owned |
| Cursor malformed/unknown | `INVALID_CURSOR` | `400`, `details.field = "cursor"` | client-owned |
| Body/query shape, bad platform, missing `push_enabled` | `VALIDATION_ERROR` | `400`, `details.field` | client-owned |
| `ErrNotificationNotFound` (missing, foreign, bad id) | `NOTIFICATION_NOT_FOUND` | `404` | client-owned |
| `ErrPushTokenConflict` (token held by another active session) | `PUSH_TOKEN_CONFLICT` | `409`, `details.field = "token"` | client-owned |
| Over a per-account budget | `RATE_LIMITED` | `429`, `details.retry_after_seconds`, `Retry-After` | client-owned |
| DB/storage/unmapped | `INTERNAL_ERROR` | `500`, opaque body | generic |
| FCM invalid token | — (internal) | token deleted; HTTP response unaffected | none |
| FCM transient/credential | — (internal) | token kept; notification kept; logged | none |
| `ErrInvalidNotification` | — (internal) | producer rolls back; no HTTP route returns it | none |

The backend never sends a user-facing message; the clients own the copy in product §3.1.1. A 404 for
a foreign notification is identical to a missing one (AC17).

## Layers and contract-first

- **Domain** (`domain/notification.go`, `domain/push_token.go`) holds the types, ports and sentinel
  errors; it imports only `context`, `time` and standard types. The repository types satisfy the
  ports; the usecase depends on the ports.
- **Usecase** owns the rules that are not SQL: limit/cursor parsing, month choice, page assembly,
  idempotent read, token validation/cap, dispatch order, metrics. It receives a `Clock` so tests do
  not depend on wall time.
- **Repository** owns SQL and transactions. `NotificationWriter` is a repository type because it
  needs `*sql.Tx`; it does not leak SQL into `domain`.
- **Delivery** owns HTTP shape, strict JSON (`DecodeJSONBodyStrict`, like the other routes), status
  and envelope. It calls one usecase method per handler.
- **`pkg/push`** is a framework package, not an app module: `Sender` interface, `Register`/`New`
  registry, `pkg/push/fcm` driver. `cmd` blank-imports the driver. This matches `pkg/database`,
  `pkg/secrets` and `pkg/storage`.
- **Contract-first**: the eight operations are published at v4.2.0 (2026-12-09). This design names
  them by the table in `requirements.md` and does not hand-edit generated code. The code phase
  reconciles the handlers with the published contract, not the other way round.

## Config and lifecycle

| Key | Dev default | Validation |
|---|---|---|
| `notification.page_size` | `50` | `> 0` |
| `notification.max_page_size` | `100` | `>= page_size` |
| `notification.max_tokens_per_user` | `10` | `> 0` |
| `notification.rate_limit.read.max` / `.window` | `120` / `1m` | `> 0` |
| `notification.rate_limit.write.max` / `.window` | `60` / `1m` | `> 0` |
| `notification.rate_limit.token.max` / `.window` | `10` / `1m` | `> 0` |
| `notification.push.enabled` | `false` (dev), `true` (prod) | boolean |
| `notification.push.provider` | `fcm` | registered provider when enabled |
| `notification.push.project_id` | empty (dev) | required when enabled |
| `notification.push.timeout` | `5s` | `> 0` |

`Validate()` reports every invalid key together, like the other sections. `cmd/main.go`: build the
repository, usecase and dispatcher; create the sender once (`push.New`); when enabled, call
`Connect(ctx)` and fail startup on a credential/project error; when disabled, use the no-op sender
and log once. The HTTP server keeps its existing graceful shutdown; the sender has no background
worker in v1.

Readiness: the database is already checked by the service. Push is **not** a readiness dependency
(best-effort); a runtime FCM outage does not fail readiness, it only raises the failure counter.

## Authn / authz

- Every public route is under `/v1`, wrapped `noStore` **outermost**, then
  `authMiddleware.AuthenticateFunc` → `activeSession` → `UserRateLimit` → handler. AC9 covers errors
  too: `noStore` inside auth/rate-limit would leave `401`/`429` without the header (the profile routes
  do that; do not copy them). `user_id` and `sid` come from verified claims only; no route accepts an
  account id. A request with no `sid`, or with a revoked/expired session, is `401` before any handler
  runs.
- `MarkRead`/`DeleteToken` scope by `(id/token, user_id)` in SQL; a foreign row is a 404/`false`,
  never a 403 that would confirm existence.
- Producer methods (`InsertTx`, `DeleteByTargetTx`, `Dispatch`) are internal Go interfaces, not HTTP
  routes; they are wired only into the producer and the job.
- The push address is a secret-like identifier: it is never in a URL, query, log or error. The FCM
  driver holds it only in memory for the call.

## Observability

| Event / metric | Fields | Never |
|---|---|---|
| `notification.created` | `user_id`, `notification_id`, `type`, `created` | title, body, name, note |
| `notification.list.page` | `user_id`, `month`, `count`, `has_more` | cursor contents, text |
| `notification.read` / `read_all` | `user_id`, `notification_id`, `changed` / `updated` | text |
| `notification.settings.update` | `user_id`, `push_enabled` | — |
| `notification.token.register/delete` | `user_id`, `platform`, `token_id`, `deleted` | full token |
| `notification.push.done` | `notification_id`, `user_id`, `sent`, `failed`, `skipped` | text |
| `notification.push.token` | `notification_id`, `user_id`, `token_id`, `result`, `error_code`, `latency_ms` | token, payload |
| `notification.push.load_failed` | `notification_id`, error class | text |
| `notification_created_total{type}` | counter | — |
| `notification_push_total{result}` | counter (`sent`, `failed`, `invalid_token`, `skipped_*`) | — |
| `notification_push_duration_ms` | histogram | — |

## Test plan

| Test | Proves | Level | Location |
|---|---|---|---|
| Table-driven cursor encode/decode: valid, malformed, wrong month, too long | AC6, AC10 | B | `usecase/notification_usecase_test.go` |
| Month bucket: every case of `docs/product/notification/rules/month-bucket.json`, including DST | AC2, AC11 | B | `usecase/notification_month_test.go` |
| List page: empty inbox, newest month, more than limit in a month, next older month, last page | AC2–AC5, AC7 | B | `repository/postgres_notification_repository_test.go` |
| Keyset: two rows with the same `created_at`, no skip/repeat across pages | AC10 | B | repository test with real Postgres |
| Cross-account list/read/count: user B sees only B, foreign id → uniform 404 | AC1, AC17, AC21, AC41 | B | repository + handler tests |
| Unread count, mark one (unread/read/foreign/bad id), mark all (some/none) | AC13–AC18 | B | usecase + repository tests |
| Read does not delete; list still returns it | AC19 | B | repository test |
| Opening the list does not change `read_at` | AC20 (Q-1 confirmed 2026-12-09) | B | usecase test |
| Settings: default true, update, invalid body, switch off skips push, on resumes | AC22–AC26 | B | usecase + dispatch tests with a fake sender |
| Token upsert: new, same token twice, token moves account, cap eviction, invalid fields | AC27–AC30, AC33 | B | repository + handler tests |
| Delete token: own, unknown, foreign, idempotent, not in URL/log | AC31, AC33 | B | handler + repository tests |
| Session binding: revoked/expired session → no token selected; a missed delete does not push | AC32 | B | repository test with `user_sessions` |
| `InsertTx`: created, conflict, rollback, validation, unique per user | AC34–AC38 | B | repository test with real Postgres |
| `InsertTx` never calls the sender; commit then dispatch does | AC39, AC44, AC49 | B | usecase test with a fake sender and a fake tx |
| `DeleteByTargetTx`: deletes own target rows, idempotent, foreign user untouched | AC40–AC41, AC57 | B | repository test |
| Dispatch: one message per active token, skip account switch/no token, per-token failure continues | AC42–AC44 | B | dispatch test with a fake sender |
| Invalid token → row deleted; transient → row kept; no PII in logs | AC45–AC48 | B | dispatch test + capture logger |
| FCM driver: request path/body/auth header, timeout, invalid/transient classification | AC50–AC53 | B | `pkg/push/fcm/fcm_test.go` with `httptest` |
| Memorial integration: two job runs → one row, no second push, plan still rolls; delete → rows gone | AC54–AC57 | B/C | repository test + e2e with a seeded entry |
| Route wiring: each notification route has auth, limit and no-store; auth rejects | AC8, AC9, AC12, AC21, AC33 | A/B | `cmd/notification_routes_test.go` |
| Full list/read/settings/token flow over HTTP | AC1–AC33 | C | `e2e/notification_e2e_test.go` (Docker Postgres) |
| `go build ./...`, `go vet ./...` | C-1, C-2, C-7 | A | CI/local |
| `go test -short ./...`, `go test ./services/appService/e2e/` | all | B/C | local |

Manual / not automated: physical iOS and Android push delivery, the permission-denied hint, and the
deep link from a push (needs a Firebase project and a device, A-1). They are listed in `tasks.md`
Phase 7 and are owner-level checks, not unit tests.

## Deliberately stubbed

- **No push worker/queue.** `Dispatch` sends inline after commit and does not retry (TD-1). A future
  queue is a backend-only change (ADR-0001 revisit condition).
- **No retention job.** No age-based deletion in v1 (Q-2 confirmed 2026-12-09); TD-2 tracks a
  future policy and cleanup job.
- **Contract published, no generated client.** The operations are in `openapi.yaml` v4.2.0; this
  change writes no generated client or handler (TD-3 resolved).
- **One stored language.** `title`/`body` are stored in Vietnamese; clients display them as-is. No
  localization column or translation job in v1 (TD-4).
- **No admin composer.** Only producers create notifications; no back-office screen.

## Known gaps

- **Age-based retention** is not built: Q-2 confirmed there is no time-based deletion in v1 (2026-12-09);
  TD-2 tracks a future policy and cleanup job.
- **A-1** blocks physical-device push QA and production delivery; the inbox works without it.
- The memorial Phase 10 job still needs its own implementation (memorial `tasks.md` Phase 10); this
  spec only supplies the writer, the dispatcher and the delete hook.
