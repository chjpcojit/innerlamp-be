# Requirements — notification

Version: 1.3
Last updated: 2026-12-09
Status: **implemented — pending merge** (2026-12-09): migration `0042`, domain/usecase/repository/handler/routes, `pkg/push` + FCM, job memorial Phase 10. Contract v4.2.0 (409 token conflict). Q-1…Q-3 confirmed 2026-12-09; review vòng 1 findings fixed 2026-12-09.
Module: `notification`
Code: `services/appService/{domain,usecase,repository,delivery/http}`, `pkg/push{,/fcm}`, `cmd/memorialreminders`
Mode: Prospective
Product spec: `docs/product/notification/product.md` @ v1.1
Contract: `docs/specs/api/openapi.yaml` @ v4.2.0 — the eight notification operations were published 2026-12-09. This file defines the behavior; the contract owns the wire shape. No AC changed when the contract was written.
Architecture: ADR-0001 (inbox on every platform, push through FCM on iOS/Android) and ADR-0002 (server-side memorial reminders, account time zone) — both Accepted 2026-10-14
Implements: BR-NTF-01…10, FR-NTF-001…008, NFR-NTF-01…07; and for the first producer BR-MEM-12, BR-MEM-13, FR-MEM-008, NFR-MEM-02, NFR-MEM-04

> See `changelog.md` in this folder for the version history of this spec.

This is the backend (layer 2) spec for the shared **notification inbox and push** feature. Product
behavior — one inbox per account, the list on every platform, push only on the apps, one account
switch, privacy of the text, month pages — lives in `docs/product/notification/product.md` and is
not repeated here. This file says how the backend implements those rules, the data it keeps, the
operations it exposes, and what the first producer (memorial) consumes.

## Scope and product constraints

- **One inbox row per real event.** The producer supplies an idempotency key; the database enforces
  uniqueness per account. The job retry, an overlapping run, or a request retry never creates a
  second row (BR-NTF-06, memorial AC42).
- **Inbox is the source of truth.** Push is best-effort and happens **after** the producer's
  transaction commits; a failed push never rolls back or removes the inbox row (BR-NTF-02,
  ADR-0001).
- **Push on iOS and Android only.** The website reads the list and changes read state; it never
  registers a push address (BR-NTF-02).
- **One account switch, push only.** `users.push_notifications_enabled` stops push for the whole
  account; it never hides the list or changes the unread count (BR-NTF-04).
- **Privacy.** `notifications.title` and `notifications.body` never contain the deceased relative's
  name, note or photo; the push payload is built from those two columns and the target ids. The name
  is read from the memorial entry only when the client shows the detail (BR-NTF-05, NFR-MEM-02).
- **Month pages in the account time zone.** `users.timezone` (migration `0041`) decides which
  calendar month a notification belongs to; a page never mixes months (BR-NTF-03).
- **Product decisions Q-1…Q-3 are settled (2026-12-09).** Opening the list does not mark anything
  read; "mark all read" covers every unread notification of the account; read notifications are kept
  indefinitely in v1. See "Resolved questions".
- **The contract is published.** `docs/specs/api/openapi.yaml` v4.2.0 (2026-12-09) carries the
  eight operations in "Contract surface"; this feature implements it in a separate code change. The
  ACs below remain the source of truth for behavior.

## US-NTF-01: Read the notification list

> As a **signed-in user**,
> I want **to see my notifications newest first, one month at a time**,
> so that **I can catch up without loading my whole history**.

### Acceptance criteria (EARS)

1. WHEN a `GET /v1/notifications` request arrives with a valid access token, THE SYSTEM SHALL return
   `200` with `data.items` holding **only** notifications whose `user_id` is the token's user,
   ordered by `created_at` DESC then `id` DESC. (BR-NTF-01)
2. WHEN the request has no `cursor`, THE SYSTEM SHALL return the **newest calendar month** in
   `users.timezone` that contains at least one notification of the user, its notifications newest
   first up to `limit`, and `data.month` as `YYYY-MM`. WHEN the user has none, THE SYSTEM SHALL
   return `items: []`, `month: null`, `has_more: false`, `next_cursor: null`. (BR-NTF-03)
3. WHEN the newest month holds more than `limit` notifications, THE SYSTEM SHALL return the newest
   `limit` of that month and a `next_cursor` that continues **the same month**; `month` SHALL stay
   the same. (BR-NTF-03)
4. WHEN a page reaches the end of a month and older notifications exist, THE SYSTEM SHALL return a
   `next_cursor` that starts the **next older month that contains at least one notification**, with
   `has_more: true`; WHEN no older notification exists, THE SYSTEM SHALL return
   `has_more: false` and `next_cursor: null`. (BR-NTF-03)
5. WHEN `limit` is absent, THE SYSTEM SHALL use `notification.page_size` (dev `50`); WHEN `limit`
   is greater than `notification.max_page_size` (dev `100`), THE SYSTEM SHALL cap it to the maximum;
   WHEN `limit` is present but not a positive integer, THE SYSTEM SHALL return `400 INVALID_LIMIT`
   with `details.field = "limit"`. (platform)
6. WHEN `cursor` is present but is malformed, longer than 512 characters, or its month does not
   match its timestamp in the account time zone, THE SYSTEM SHALL return `400 INVALID_CURSOR` with
   `details.field = "cursor"` and SHALL NOT return any notification. (platform)
7. WHEN a notification is returned, THE SYSTEM SHALL include `id`, `type`, `title`, `body`,
   `target` (`{type, id}` or `null`), `target_date` (`YYYY-MM-DD` or `null`), `read_at` (RFC 3339 UTC
   or `null`) and `created_at` (RFC 3339 UTC), and SHALL NOT return `user_id`, `idempotency_key` or
   any device push address. (BR-NTF-01, NFR-NTF-05)
8. WHEN the request carries no valid access token (missing, expired, wrong token type), THE SYSTEM
   SHALL return `401 UNAUTHORIZED` and SHALL NOT read or return anything. (BR-NTF-01)
9. THE SYSTEM SHALL set `Cache-Control: no-store` on every notification response, including errors.
   (NFR-NTF-05)
10. WHILE two notifications share `created_at`, THE SYSTEM SHALL order them by `id` DESC, and a
    `next_cursor` SHALL neither skip nor repeat a row across consecutive pages (keyset pagination,
    no offset). (platform)
11. WHEN the account time zone has a daylight-saving transition in the month, THE SYSTEM SHALL
    compute the month boundaries from the local calendar in that zone, converting the start and end
    to UTC; every case of `docs/product/notification/rules/month-bucket.json` SHALL pass. (BR-NTF-03,
    NFR-NTF-01)
12. WHEN the account exceeds `notification.rate_limit.read` (dev `120` requests per minute), THE
    SYSTEM SHALL return `429 RATE_LIMITED` with `details.retry_after_seconds` and the `Retry-After`
    header, and SHALL NOT run the handler. This budget is separate from the `/v1/users/me` profile
    budget. (NFR-NTF-05)

## US-NTF-02: Unread count and read state

> As a **signed-in user**,
> I want **to see how many notifications are unread and mark them read**,
> so that **the badge reflects what I have actually seen**.

### Acceptance criteria (EARS)

13. WHEN `GET /v1/notifications/unread-count` arrives with a valid access token, THE SYSTEM SHALL
    return `200` with `data.unread_count` equal to the number of the user's notifications with
    `read_at IS NULL`, across every month and type. (BR-NTF-03)
14. WHEN the user has no unread notification, THE SYSTEM SHALL return `200` with
    `unread_count: 0` (never `null`). (BR-NTF-03)
15. WHEN `POST /v1/notifications/{id}/read` arrives with a valid access token AND the notification
    exists, belongs to the user and is unread, THE SYSTEM SHALL set `read_at` to the server's clock
    in UTC and return `200` with `{id, read_at}`. (BR-NTF-03)
16. WHEN the notification exists, belongs to the user and is already read, THE SYSTEM SHALL return
    `200` with the **stored** `read_at` unchanged — the operation is idempotent. (BR-NTF-03)
17. WHEN `{id}` is not a positive integer, does not exist, or belongs to another user, THE SYSTEM
    SHALL return the **same** `404 NOTIFICATION_NOT_FOUND` for all three and SHALL NOT change any
    row — another account cannot learn that the notification exists. (BR-NTF-01, NFR-NTF-05)
18. WHEN `POST /v1/notifications/read-all` arrives with a valid access token, THE SYSTEM SHALL set
    `read_at` to the server's clock for **every** unread notification of the user, including months
    not loaded by the client, and return `200` with `{updated: n}`; WHEN none is unread it SHALL
    return `{updated: 0}`. (BR-NTF-03, Q-3 confirmed 2026-12-09)

19. WHEN a notification is read, THE SYSTEM SHALL NOT delete it or hide it from
    `GET /v1/notifications`; only `read_at` changes, and the row remains in its month page.
    (BR-NTF-03, NFR-NTF-06)
20. WHEN the user opens the notification list, THE SYSTEM SHALL NOT change `read_at` by itself;
    only AC15 or AC18 changes it. (BR-NTF-03, Q-1 confirmed 2026-12-09)

21. WHEN a read-state request carries no valid access token, THE SYSTEM SHALL return `401` and
    change nothing; WHEN it exceeds `notification.rate_limit.write` (dev `60` per minute), THE
    SYSTEM SHALL return `429 RATE_LIMITED` with `Retry-After` and change nothing. (NFR-NTF-05)

## US-NTF-03: Account push switch

> As a **signed-in user**,
> I want **to stop push on all my devices with one switch while keeping the inbox**,
> so that **I am not disturbed but do not lose a reminder**.

### Acceptance criteria (EARS)

22. WHEN `GET /v1/users/me/notification-settings` arrives with a valid access token, THE SYSTEM
    SHALL return `200` with `data.push_enabled` read from `users.push_notifications_enabled`, which
    is `true` for every account that never changed it. (BR-NTF-04)
23. WHEN `PATCH /v1/users/me/notification-settings` arrives with a valid access token and a JSON
    body `{"push_enabled": <boolean>}`, THE SYSTEM SHALL store the value and return `200` with the
    stored value; sending the same value again SHALL succeed without change. (BR-NTF-04)
24. WHEN the body is `{}`, has an unknown key, or `push_enabled` is not a boolean, THE SYSTEM SHALL
    return `400 VALIDATION_ERROR` with `details.field = "push_enabled"` and SHALL NOT change the
    stored value. (platform)
25. WHEN `push_enabled` is `false`, THE SYSTEM SHALL send no push to any token of that user from
    the next dispatch, and SHALL NOT change the inbox row, the list, the unread count or the read
    state. WHEN it is `true` again, THE SYSTEM SHALL push to the tokens still bound to an active
    session, without re-registration. (BR-NTF-04)
26. THE SYSTEM SHALL keep one switch per account (not per device) and SHALL NOT read, store or
    change the operating system's push permission; a device that denies permission simply receives
    nothing. (BR-NTF-04, FR-NTF-006)

## US-NTF-04: Register and remove a device push address

> As a **signed-in user**,
> I want **my signed-in devices to receive push, and a signed-out device to stop**,
> so that **a shared phone does not keep receiving my reminders**.

### Acceptance criteria (EARS)

27. WHEN `PUT /v1/users/me/push-tokens` arrives with a valid access token and a body
    `{token, platform, device_name?}`, THE SYSTEM SHALL upsert one row keyed by the token, set
    `user_id` to the token's user and `session_id` to the `sid` claim of the access token, update
    `last_seen_at`, and return `200` with `{registered: true}`. Re-sending the same token SHALL
    leave one row and SHALL NOT fail. (BR-NTF-07, FR-NTF-004)
28. WHEN the token is already registered to another account (a shared device signs in to a second
    account) **and that account's session is revoked or expired**, THE SYSTEM SHALL move that row to
    the caller's user and session, so the previous account no longer receives push through it.
    (BR-NTF-07, NFR-NTF-05)
28b. WHEN the token is already registered to another account **whose session is still active**, THE
    SYSTEM SHALL return `409 PUSH_TOKEN_CONFLICT` with `details.field = "token"` and SHALL NOT change
    the owner: an active install cannot be stolen by another signed-in account. (BR-NTF-07, NFR-NTF-05)
29. WHEN `token` is blank or longer than 512 characters, `platform` is not `ios` or `android`, or
    `device_name` is longer than 128 characters, THE SYSTEM SHALL return `400 VALIDATION_ERROR`
    with `details.field` naming the field and SHALL NOT write a row. (platform)
30. WHEN the caller already has `notification.max_tokens_per_user` (dev `10`) rows and registers a
    new token, THE SYSTEM SHALL delete the row with the oldest `last_seen_at` in the same
    transaction, serialized by locking the account's `users` row, so two concurrent registrations
    cannot leave more than the cap. (NFR-NTF-03)
31. WHEN `DELETE /v1/users/me/push-tokens` arrives with a valid access token and body `{token}`,
    THE SYSTEM SHALL delete only the caller's row for that token and return `200` with
    `{deleted: true}`; WHEN the token is unknown or belongs to another user it SHALL return `200`
    with `{deleted: false}` without deleting anything. The token SHALL NOT appear in a URL, query
    string or log. (BR-NTF-07, NFR-NTF-05)
32. WHEN a session is revoked by `POST /v1/auth/logout`, THE SYSTEM SHALL stop pushing to every
    token bound to that session from the next dispatch: dispatch SHALL select only tokens whose
    `session_id` belongs to a session of the same user with `is_revoked = false` and
    `expires_at > now()`. The token row SHALL be removed by the client's AC31 call and/or pruned by
    the next dispatch; correctness SHALL NOT depend on that delete. The logout request SHALL NOT
    need a new body field. (BR-NTF-07, FR-NTF-007)
33. WHEN a token request carries no valid access token, THE SYSTEM SHALL return `401` and write
    nothing; WHEN it exceeds `notification.rate_limit.token` (dev `10` per minute), THE SYSTEM SHALL
    return `429 RATE_LIMITED` with `Retry-After`. (NFR-NTF-05)

## US-NTF-05: Producer write contract

> As a **backend feature that notifies a user**,
> I want **to insert a notification inside my own transaction, exactly once**,
> so that **my business write and the notification either commit together or not at all**.

### Acceptance criteria (EARS)

34. THE SYSTEM SHALL expose `InsertTx(ctx, tx, n)` that inserts one notification row
    (`user_id`, `type`, `title`, `body`, `target_type`, `target_id`, `idempotency_key`) **inside the
    caller's transaction** and returns the row id and `created = true`; it SHALL NOT begin, commit
    or roll back the transaction. (BR-NTF-06, NFR-NTF-04)
35. WHEN a row with the same `(user_id, idempotency_key)` already exists, `InsertTx` SHALL insert
    nothing (`ON CONFLICT DO NOTHING`), return the existing row id and `created = false`, and SHALL
    NOT modify the existing row (title, body, target and `read_at` stay as they were). (BR-NTF-06)
36. THE SYSTEM SHALL enforce uniqueness on `(user_id, idempotency_key)`, not on the key alone; two
    accounts may use the same key and receive one row each. (BR-NTF-06)
37. WHEN `idempotency_key` is blank or longer than 200 characters, `type` is blank or not a known
    type, `title` is blank or longer than 120 characters, `body` is blank or longer than 500
    characters, exactly one of `target_type`/`target_id` is set, or `target_date` is set without a
    target, THE SYSTEM SHALL return `ErrInvalidNotification` and SHALL NOT insert a row. (platform)
38. WHEN the caller rolls back after `InsertTx`, THE SYSTEM SHALL leave no notification row; WHEN
    `InsertTx` fails for a reason other than a uniqueness conflict, it SHALL return the error and
    the caller SHALL be able to roll back. (NFR-NTF-04)
39. THE SYSTEM SHALL NOT send a push from inside `InsertTx`; a producer SHALL call the push
    dispatcher only **after** its transaction commits. (BR-NTF-02, NFR-NTF-04)
40. THE SYSTEM SHALL expose `DeleteByTargetTx(ctx, tx, userID, targetType, targetID)` that deletes
    the user's notifications for that target **inside the caller's transaction** and returns the
    count; repeating it SHALL delete zero and SHALL NOT fail. The memorial delete calls it with
    `targetType = "memorial"` so a deleted entry's reminders leave the inbox in the same
    transaction (memorial AC22, BR-MEM-12). (BR-NTF-03, BR-NTF-08)
41. `DeleteByTargetTx` SHALL filter by `user_id` and SHALL never delete another account's rows, even
    when the target id collides. (NFR-NTF-05)

## US-NTF-06: Dispatch push after commit

> As the **notification feature**,
> I want **to send a committed notification to the user's active devices, best-effort**,
> so that **a push failure never damages the inbox**.

### Acceptance criteria (EARS)

42. WHEN `Dispatch(ctx, notificationID)` runs for a committed notification whose user has
    `push_enabled = true`, THE SYSTEM SHALL load every token bound to an active session of that user
    and send one FCM message per token with the stored `title` and `body`, and data
    `{notification_id, type, target_type, target_id, target_date}`. (BR-NTF-02, FR-NTF-004)
43. WHEN the user's `push_enabled` is `false`, or the user has no token bound to an active session,
    `Dispatch` SHALL send nothing, SHALL return no error, and SHALL leave the inbox row unchanged;
    it SHALL count the notification as skipped. (BR-NTF-04, FR-NTF-006)
44. WHEN one token fails, `Dispatch` SHALL continue with the remaining tokens, SHALL record the
    per-token result, and SHALL NOT return an error that makes the producer roll back, delete the
    inbox row, or change its plan. (BR-NTF-02, memorial AC43)
45. WHEN FCM attributes an error to the registration token — status `UNREGISTERED`, or
    `INVALID_ARGUMENT` carrying a token error code / a field violation naming the token — THE SYSTEM
    SHALL delete that token row and SHALL NOT affect the other tokens or the inbox row. A bare 404,
    a payload-caused `INVALID_ARGUMENT`, and every credential/quota/5xx error SHALL keep the token
    (AC46). (BR-NTF-07, FR-NTF-007)
46. WHEN FCM answers `401`/`403` (credential or configuration), `429`, a `5xx`, or the call times
    out, THE SYSTEM SHALL keep the token, log the error code, and SHALL NOT retry in v1; the
    notification SHALL stay in the inbox. (NFR-NTF-04)
47. THE SYSTEM SHALL NOT log `title`, `body`, a relative's name or note, the full push address, or
    the FCM payload at any level; a push log line SHALL carry only ids (`notification_id`,
    `user_id`, token row id), the result and an error code. (BR-NTF-05, NFR-NTF-01)
48. THE SYSTEM SHALL build the push payload only from `notifications.title` and
    `notifications.body`, and SHALL NOT append the relative's name or read the memorial entry during
    dispatch. (BR-NTF-05, NFR-NTF-01)
49. WHEN `Dispatch` is called more than once for the same notification, THE SYSTEM SHALL NOT create
    a second inbox row (it never writes the inbox); v1 does not deduplicate pushes across calls,
    which is the accepted trade-off in TD-1. (BR-NTF-02, NFR-NTF-04)

## US-NTF-07: FCM driver

> As the **backend**,
> I want **one push interface with an FCM HTTP v1 driver using the service's own identity**,
> so that **the producer does not depend on a vendor SDK or a key file**.

### Acceptance criteria (EARS)

50. `pkg/push` SHALL define a `Sender` interface over a `Message{Token, Title, Body, Data}` and a
    result; `pkg/push/fcm` SHALL implement it by calling FCM HTTP v1
    `POST https://fcm.googleapis.com/v1/projects/{project}/messages:send`. No other package SHALL
    call FCM directly. (ADR-0001)
51. THE SYSTEM SHALL authenticate to FCM with Application Default Credentials scoped
    `https://www.googleapis.com/auth/firebase.messaging`; it SHALL NOT read a service-account key
    file, a token or a project secret from the request, the repository or a log. (NFR-NTF-05)
52. WHEN `notification.push.enabled` is `true` and the provider, project id or ADC is missing at
    startup, THE SYSTEM SHALL fail fast with a configuration error; WHEN it is `false` (dev
    default), THE SYSTEM SHALL start with a no-op sender and log once that push is off. (platform)
53. WHEN an FCM call exceeds `notification.push.timeout` (dev `5s`), THE SYSTEM SHALL cancel it,
    classify it as transient and SHALL NOT retry it in v1. (NFR-NTF-04)

## US-NTF-08: Memorial Phase 10 integration

> As the **memorial reminder job**,
> I want **to write the reminder in the same transaction as the plan roll and push after commit**,
> so that **no reminder is lost or duplicated**.

### Acceptance criteria (EARS)

54. WHEN the memorial job processes a due entry, THE SYSTEM SHALL call `InsertTx` in the **same
    transaction** as the plan roll with `type = "memorial_reminder"`,
    `target_type = "memorial"`, `target_id = memorial_id`, `target_date = next_anniversary_date`,
    `idempotency_key = "memorial:<memorial_id>:<next_anniversary_date YYYY-MM-DD>"`, `title =
    "Sổ giỗ"`, and `body` chosen from product §3.1.1 by the days left at send time and the
    relationship (`OTHER` → "người thân"), never the name. (FR-NTF-008, BR-MEM-13)
55. WHEN the key already exists, `InsertTx` SHALL return `created = false`, the job SHALL NOT push
    again, and the job SHALL still roll the plan forward (memorial AC42). (BR-NTF-06)
56. WHEN the transaction commits and `created = true`, THE SYSTEM SHALL call
    `Dispatch(ctx, notificationID)` **after** the commit; WHEN the push fails, THE SYSTEM SHALL log
    ids only and SHALL NOT remove the notification or change the plan (memorial AC43). (BR-NTF-02)
57. WHEN a memorial is deleted, THE SYSTEM SHALL call `DeleteByTargetTx` with
    `targetType = "memorial"` in the same transaction as the delete, so no memorial reminder remains
    in the inbox (memorial AC22, BR-MEM-12). (BR-NTF-08)

## API contract (published in `docs/specs/api/openapi.yaml` @ v4.2.0)

Every route below is under `/v1`, requires `Authorization: Bearer <access token>` with the standard
auth middleware, reads `user_id` and `sid` from the token, and serves `Cache-Control: no-store`.
`user_id` is **never** accepted from a path, query or body.

| Method | Path | Auth | Success | Failure codes |
|---|---|---|---|---|
| GET | `/v1/notifications` | RequireAuth | `200` `{items: [Notification], month, has_more, next_cursor}` | 400 `INVALID_LIMIT` / `INVALID_CURSOR`, 401, 429, 500 |
| GET | `/v1/notifications/unread-count` | RequireAuth | `200` `{unread_count}` | 401, 429, 500 |
| POST | `/v1/notifications/{id}/read` | RequireAuth | `200` `{id, read_at}` | 401, 404 `NOTIFICATION_NOT_FOUND`, 429, 500 |
| POST | `/v1/notifications/read-all` | RequireAuth | `200` `{updated}` | 401, 429, 500 |
| GET | `/v1/users/me/notification-settings` | RequireAuth | `200` `{push_enabled}` | 401, 429, 500 |
| PATCH | `/v1/users/me/notification-settings` | RequireAuth | `200` `{push_enabled}` | 400 `VALIDATION_ERROR`, 401, 429, 500 |
| PUT | `/v1/users/me/push-tokens` | RequireAuth | `200` `{registered: true}` | 400 `VALIDATION_ERROR`, 401, 429, 500 |
| DELETE | `/v1/users/me/push-tokens` | RequireAuth | `200` `{deleted}` | 400 `VALIDATION_ERROR`, 401, 429, 500 |

Published shapes (mirror of the contract; the contract is authoritative — clients code against it):

| Shape | Fields |
|---|---|
| `Notification` | `id` int64, `type` string (`memorial_reminder` in v1), `title` string (≤120), `body` string (≤500), `target` `{type, id}` or `null`, `target_date` `YYYY-MM-DD` or `null`, `read_at` RFC 3339 UTC or `null`, `created_at` RFC 3339 UTC |
| `NotificationPage` | `items` array (never `null`), `month` `YYYY-MM` or `null`, `has_more` bool, `next_cursor` opaque string or `null` |
| `NotificationSettings` | `push_enabled` bool |
| `PushTokenRequest` | `token` string (1–512), `platform` `ios`/`android`, `device_name` string ≤128 optional |
| `PushTokenDeleteRequest` | `token` string (1–512) |

New error codes for the contract: `NOTIFICATION_NOT_FOUND` (404, uniform for missing/foreign),
`INVALID_CURSOR` (400, `details.field = "cursor"`), `INVALID_LIMIT` (400,
`details.field = "limit"`). Existing codes reused: `VALIDATION_ERROR`, `UNAUTHORIZED`,
`RATE_LIMITED`, `INTERNAL_ERROR`.

Not exposed: the idempotency key, `user_id`, device push addresses, FCM message ids, and any
producer-only method (`InsertTx`, `DeleteByTargetTx`, `Dispatch`).

## Persistence (proposed migration `0042_notifications.sql`)

| Table / column | Definition | Purpose |
|---|---|---|
| `notifications.id` | `BIGSERIAL PRIMARY KEY` | Identity |
| `notifications.user_id` | `BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE` | Owner; always from the token or the producer, never the client |
| `notifications.type` | `VARCHAR(32) NOT NULL` | `memorial_reminder` in v1; no DB enum so a new type needs no migration |
| `notifications.title` | `VARCHAR(120) NOT NULL` | Push/list title, e.g. "Sổ giỗ" |
| `notifications.body` | `VARCHAR(500) NOT NULL` | Relationship-only text; no name/note |
| `notifications.target_type` | `VARCHAR(32) NULL` | `memorial` in v1 |
| `notifications.target_id` | `BIGINT NULL` | `memorial_id` in v1 |
| `notifications.target_date` | `DATE NULL` | The date the notification is about (the anniversary date for a memorial reminder) |
| `notifications.idempotency_key` | `VARCHAR(200) NOT NULL` | Producer event identity |
| `notifications.read_at` | `TIMESTAMPTZ NULL` | `NULL` = unread |
| `notifications.created_at` | `TIMESTAMPTZ NOT NULL DEFAULT now()` | Ordering and month pages |
| `notifications` unique | `UNIQUE (user_id, idempotency_key)` | One row per event per account |
| `notifications` check | `(target_type IS NULL) = (target_id IS NULL)` | Both or neither |
| `notifications` index | `(user_id, created_at DESC, id DESC)` | List page |
| `notifications` index | `(user_id) WHERE read_at IS NULL` | Unread count |
| `notifications` index | `(user_id, target_type, target_id)` | Delete by target |
| `user_push_tokens.id` | `BIGSERIAL PRIMARY KEY` | Identity |
| `user_push_tokens.user_id` | `BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE` | Owner |
| `user_push_tokens.token` | `VARCHAR(512) NOT NULL UNIQUE` | FCM address; one row per app install |
| `user_push_tokens.session_id` | `VARCHAR(64) NOT NULL REFERENCES user_sessions(session_id) ON DELETE CASCADE` | Bound to the session that registered it; revoked session = no push |
| `user_push_tokens.platform` | `VARCHAR(16) NOT NULL CHECK (platform IN ('ios','android'))` | Mobile only |
| `user_push_tokens.device_name` | `VARCHAR(128) NULL` | Operations only |
| `user_push_tokens.created_at` / `last_seen_at` | `TIMESTAMPTZ NOT NULL DEFAULT now()` | Cap eviction and prune |
| `user_push_tokens` index | `(user_id, last_seen_at DESC)`, `(session_id)` | Dispatch and prune |
| `users.push_notifications_enabled` | `BOOLEAN NOT NULL DEFAULT true` | Account switch; additive column |

Why `user_push_tokens` is keyed by `session_id` rather than `user_devices.id`: the app cannot name
its `user_devices` row (the server computes the fingerprint at login), while the access token
already carries the session id (`sid`). Binding to the session makes sign-out stop push even when
the client's delete call is lost, without adding a field to the logout contract.

## Out of scope (this feature boundary)

- ~~Writing the published OpenAPI contract~~ — done 2026-12-09 (`docs/specs/api/openapi.yaml` v4.2.0).
- A push worker/queue, retries with backoff, dead-lettering — ADR-0001 chose direct best-effort
  sends; moving to a queue is a future decision (TD-1).
- Time-based deletion of old notifications — not in v1 (Q-2 confirmed 2026-12-09); TD-2 tracks a
  future policy and cleanup job.
- Notification types other than `memorial_reminder` — each producer's own product spec
  (BR-NTF-09).
- A back-office screen to compose or resend a notification.
- Rich push, grouping, per-type preferences, quiet hours, digests, localization of stored text.
- Reading or changing the device's push permission; the server never learns it.
- A web push channel or a service worker.
- The memorial job itself (memorial Phase 10), beyond the integration contract in AC54–AC57.

## Open questions

None — Q-1, Q-2 and Q-3 were confirmed by the product owner on 2026-12-09:

| ID | Decision | Date |
|---|---|---|
| Q-1 | Opening the notification list does **not** mark anything read; only opening one notification or "Đọc tất cả" does. | 2026-12-09 |
| Q-2 | Read notifications are kept **indefinitely in v1**; only deleting the target or the account removes them. There is no time-based cleanup job; TD-2 tracks a future policy. | 2026-12-09 |
| Q-3 | "Đọc tất cả" marks **every** unread notification of the account, including months not loaded. | 2026-12-09 |

> ⚠️ Not confirmed: the Firebase project(s) and APNs key are not registered yet — this blocks
> physical-device push QA and production delivery (AC42–AC53), not the inbox, list or read state. (A-1)

## Notes and platform decisions

- **Read state and retention (2026-12-09).** Q-1, Q-2 and Q-3 are closed; the ACs and the Gherkin
  scenarios below use the confirmed behavior, and no `@wip` remains for them.

- **Rate-limit budgets for the eight routes (2026-12-09).** `read` covers list, unread count and
  settings GET; `write` covers mark one/all read and settings PATCH; `token` covers push-token
  PUT/DELETE. AC12/AC21/AC33 name the groups; settings follows the same split.
- **Why one table, not one per type.** A single `notifications` table with a `type` column keeps the
  list, unread count and read state identical for every producer; the partial unread index and the
  `(user_id, created_at)` index serve all types. A new type adds no migration (BR-NTF-09).
- **Why `ON CONFLICT DO NOTHING` and not an upsert.** The producer's event is immutable. Updating an
  existing row on retry would let a later run rewrite the text the user already saw and reset
  nothing useful; `DO NOTHING` + a follow-up `SELECT` returns the existing id for the job to skip
  the push (AC35, memorial AC42).
- **Why push after commit.** Pushing before commit then failing the commit would leave a push for a
  notification that does not exist; a retry would push again (memorial design, BR-MEM-13). The worst
  case of commit-then-push is an inbox row without a push, which ADR-0001 accepts.
- **Why the token is bound to the session.** It makes sign-out stop push without changing
  `POST /v1/auth/logout` (AC32). The client still removes the token explicitly (AC31) so the row
  does not linger; the dispatcher prunes revoked/expired session tokens as a safety net.
- **Why no account id in any route.** The notification id is sequential and guessable; every query
  is scoped by `user_id` from the token, and a foreign id returns the same 404 as a missing one
  (AC17). This mirrors memorial AC15.
- **Month pages, not a fixed page size.** The product wants one month per load; a busy month can
  still exceed `limit`, so the cursor continues inside the month and only moves to the previous
  month when the current one is exhausted (AC3–AC4). The first page skips empty months, so a user
  who has not received anything this month does not see an empty first page (AC2).
- **No token value in a URL.** `DELETE /v1/users/me/push-tokens` takes the token in the body, not a
  path or query, because URLs end up in access logs and browser history (AC31, NFR-NTF-05).
