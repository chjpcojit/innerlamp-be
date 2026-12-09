# Flow — notification

Version: 1.2
Last updated: 2026-12-09
Status: implemented — diagrams mirror the Step-by-step Flows in `design.md`; code shipped 2026-12-09, pending merge.
Module: `notification`

> See `changelog.md` in this folder for the version history of this spec.

The drawings below mirror, one for one, the seven flows in `design.md`: list, mark read, register /
remove a push address, account switch, producer + dispatch, memorial integration, delete by target.
Every message traces to one Step; no step is added or dropped.

## Sequence — List the inbox (`GET /v1/notifications`)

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
    M->>L: userID from claims (L-1)
    alt over read budget
        L--xC: 429 RATE_LIMITED + Retry-After
    end
    L->>H: request
    H->>H: parse limit and cursor (L-2)
    alt invalid limit or cursor
        H--xC: 400 INVALID_LIMIT / INVALID_CURSOR
    end
    H->>U: List(ctx, userID, limit, cursor)
    U->>R: UserTimezone(ctx, userID) (L-3)
    R->>DB: SELECT timezone FROM users WHERE id=$1
    R-->>U: timezone
    U->>U: decode cursor or choose newest month (L-4)
    alt cursor malformed or month mismatch
        U--xC: 400 INVALID_CURSOR
    end
    U->>R: ListPage(ctx, userID, month, after, limit) (L-5)
    R->>DB: SELECT ... WHERE user_id=$1 AND created_at in month AND keyset ORDER BY created_at DESC, id DESC LIMIT limit+1
    R-->>U: rows (limit+1 at most)
    U->>U: build page, has_more, next_cursor (L-6)
    alt older month exists
        U->>R: NextOlderMonth(ctx, userID, monthStart)
        R->>DB: SELECT max(created_at) WHERE user_id=$1 AND created_at < monthStart
        R-->>U: older created_at or NULL
    end
    U-->>H: NotificationPage
    H-->>C: 200 envelope + Cache-Control: no-store (L-7)
```

## Sequence — Mark one or all read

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
    M->>H: userID from token (R-1)
    H->>H: parse {id} as positive int64
    alt not a positive integer
        H--xC: 404 NOTIFICATION_NOT_FOUND
    end
    H->>U: MarkRead(ctx, userID, id)
    U->>R: MarkRead(ctx, userID, id, now) (R-2)
    R->>DB: UPDATE notifications SET read_at=$3 WHERE id=$1 AND user_id=$2 AND read_at IS NULL RETURNING read_at
    alt updated
        R-->>U: read_at
    else no row updated
        R->>DB: SELECT read_at WHERE id=$1 AND user_id=$2
        alt found, already read
            R-->>U: stored read_at (idempotent)
        else missing or foreign
            R-->>U: ErrNotificationNotFound
        end
    end
    U-->>H: result
    H-->>C: 200 {id, read_at} or 404 NOTIFICATION_NOT_FOUND

    C->>M: POST /v1/notifications/read-all
    M->>H: userID from token
    H->>U: MarkAllRead(ctx, userID)
    U->>R: MarkAllRead(ctx, userID, now) (R-3)
    R->>DB: UPDATE notifications SET read_at=$2 WHERE user_id=$1 AND read_at IS NULL
    R-->>U: updated count
    H-->>C: 200 {updated}
```

## Sequence — Register or remove a push address

```mermaid
sequenceDiagram
    autonumber
    participant A as App
    participant M as authMiddleware
    participant H as NotificationHandler
    participant U as NotificationUsecase
    participant R as PushTokenRepository
    participant DB as Postgres

    A->>M: PUT /v1/users/me/push-tokens {token, platform, device_name?}
    M->>H: userID + sid from claims (T-1)
    H->>H: strict JSON + field validation
    alt invalid body
        H--xC: 400 VALIDATION_ERROR
    end
    H->>U: RegisterToken(ctx, userID, sid, input)
    U->>R: UpsertWithCap(ctx, ...) (T-2)
    rect rgb(235, 240, 255)
        Note over R,DB: one transaction
        R->>DB: INSERT ... ON CONFLICT (token) DO UPDATE SET user_id, session_id, platform, device_name, last_seen_at
        R->>DB: DELETE oldest rows of the user OFFSET max_tokens_per_user
        R->>DB: COMMIT
    end
    R-->>U: stored
    H-->>A: 200 {registered:true}

    A->>M: DELETE /v1/users/me/push-tokens {token}
    M->>H: userID from claims
    H->>U: DeleteToken(ctx, userID, token) (T-3)
    U->>R: DeleteByToken(ctx, userID, token)
    R->>DB: DELETE WHERE user_id=$1 AND token=$2
    R-->>U: deleted bool
    H-->>A: 200 {deleted:true|false}

    Note over A,DB: Sign-out is existing login code. The app calls delete first, and a missed delete is covered because dispatch joins active sessions (T-4).
```

## Sequence — Account push switch

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant M as authMiddleware
    participant H as NotificationHandler
    participant U as NotificationUsecase
    participant DB as Postgres

    C->>M: GET /v1/users/me/notification-settings
    M->>H: userID (S-1)
    H->>U: GetSettings(ctx, userID)
    U->>DB: SELECT push_notifications_enabled FROM users WHERE id=$1
    DB-->>U: bool
    H-->>C: 200 {push_enabled}

    C->>M: PATCH /v1/users/me/notification-settings {push_enabled}
    M->>H: userID (S-2)
    H->>H: strict JSON, push_enabled must be boolean
    alt invalid body
        H--xC: 400 VALIDATION_ERROR
    end
    H->>U: UpdateSettings(ctx, userID, value)
    U->>DB: UPDATE users SET push_notifications_enabled=$2 WHERE id=$1 RETURNING push_notifications_enabled
    DB-->>U: stored
    H-->>C: 200 {push_enabled}

    Note over U,DB: Dispatch reads the flag and skips every send when false, and the inbox, list and unread count are untouched (S-3).
```

## Sequence — Producer write, commit, then dispatch

```mermaid
sequenceDiagram
    autonumber
    participant P as Producer
    participant W as NotificationWriter
    participant DB as Postgres
    participant D as Dispatcher
    participant F as pkg/push/fcm

    P->>P: build NewNotification (P-1)
    P->>DB: BEGIN (producer's transaction)
    P->>W: InsertTx(ctx, tx, n) (P-2)
    W->>DB: INSERT ... ON CONFLICT (user_id, idempotency_key) DO NOTHING RETURNING id, created_at
    alt inserted
        W-->>P: id, created=true
    else conflict
        W->>DB: SELECT id, created_at WHERE user_id=$1 AND idempotency_key=$2
        W-->>P: existing id, created=false
    end
    P->>DB: UPDATE producer's own rows
    P->>DB: COMMIT (P-3)
    alt commit failed
        P-->>P: rollback, no notification, no push
    else created=true
        P->>D: Dispatch(ctx, notificationID) (P-4)
        D->>DB: load notification + user + switch (D-1)
        alt account switch off
            D-->>P: skipped_account_switch (D-3)
        else tokens
            D->>DB: SELECT active tokens JOIN user_sessions (D-2)
            loop each active token
                D->>F: Send(message) (D-4)
                alt invalid token
                    F-->>D: UNREGISTERED / INVALID_ARGUMENT
                    D->>DB: DELETE that token row (D-5)
                else sent or transient
                    F-->>D: result
                end
            end
            opt prune revoked sessions
                D->>DB: DELETE tokens of revoked/expired sessions (D-6)
            end
            D-->>P: nil, aggregate (D-7)
        end
    else created=false
        P-->>P: skip push (already sent by the earlier run)
    end
```

## Sequence — Memorial Phase 10 integration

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
    alt inserted
        W-->>S: id, created=true
    else conflict
        W-->>S: existing id, created=false
    end
    S->>DB: UPDATE memorials SET next_reminder_at, next_anniversary_date (J-6)
    S->>DB: COMMIT
    alt created=true
        J->>D: Dispatch(ctx, notificationID) (J-7)
        D-->>J: nil, aggregate
    else conflict or late skip
        J->>J: no push
    end
```

## Sequence — Delete a memorial's notifications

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
    U->>R: Delete(ctx, userID, id) (X-1)
    R->>DB: BEGIN
    R->>DB: DELETE FROM memorials WHERE id=$1 AND user_id=$2 RETURNING id
    alt row deleted
        R->>W: DeleteByTargetTx(tx, userID, "memorial", id) (X-2)
        W->>DB: DELETE FROM notifications WHERE user_id=$1 AND target_type='memorial' AND target_id=$2
        R->>DB: COMMIT (X-3)
        H-->>C: 200 {success:true}
    else missing or foreign
        R-->>U: ErrMemorialNotFound
        H-->>C: 404 MEMORIAL_NOT_FOUND
    end
```
