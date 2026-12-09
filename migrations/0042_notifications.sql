-- Notification inbox and push addresses (docs/specs/features/notification/, v1.2).
-- Additive and idempotent, forward-only. No backfill: no notification exists before this feature.
--
-- notifications is one row per message a user sees in the in-app inbox. (user_id,
-- idempotency_key) is UNIQUE so a producer that retries (the memorial reminder job) writes one row,
-- never two; the producer supplies the key. `type` has no database CHECK on purpose: a new type is
-- a product change, not a migration (BR-NTF-09).
--
-- `target_*` names the entity the notification is about (polymorphic: type + id + optional date).
-- There is no foreign key on target_id, so the producer must delete its notifications in the same
-- transaction that deletes the target (DeleteByTargetTx); target_date is the date the notification
-- is about (the anniversary date for a memorial reminder).
--
-- user_push_tokens binds a globally unique FCM address to the account and session it was
-- registered under. session_id is a real FK: logout revokes the session, and dispatch only selects
-- tokens joined to an active session, so a missed delete still stops push. Registering the same
-- token under another account moves the row (AC28).
--
-- Idempotent: ADD COLUMN IF NOT EXISTS / CREATE TABLE IF NOT EXISTS / CREATE INDEX IF NOT EXISTS.
-- Depends on 0001 (users, user_sessions).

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

-- The inbox page is (user_id, created_at DESC, id DESC); this index serves it exactly.
CREATE INDEX IF NOT EXISTS idx_notifications_user_created
    ON notifications (user_id, created_at DESC, id DESC);
-- Unread count and mark-all read scan only unread rows.
CREATE INDEX IF NOT EXISTS idx_notifications_user_unread
    ON notifications (user_id, created_at DESC) WHERE read_at IS NULL;
-- Dispatch and target deletion look rows up by the entity they are about.
CREATE INDEX IF NOT EXISTS idx_notifications_target
    ON notifications (user_id, target_type, target_id) WHERE target_type IS NOT NULL;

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
