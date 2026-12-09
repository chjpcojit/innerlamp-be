-- Memorial reminders v4.0 (sổ giỗ): move the time zone to the account and store the
-- derived reminder plan on the row.
-- Spec: docs/specs/features/memorial/design.md ("Schema memorials (sau v4.0)", Phase 8,
-- tasks.md Phase 8) and docs/specs/features/memorial/requirements.md AC17a/AC34–AC39.
--
-- users.timezone is the IANA zone the reminder times are interpreted in (AC38). Accounts that
-- have never reported a zone get Asia/Ho_Chi_Minh; dropping memorials.reminder_timezone below
-- DISCARDS the per-entry zone older clients sent, deliberately, not by defaulting it: the
-- account zone replaces it and the client reports it again on login (memorial AC37, profile
-- AC34–AC36). No attempt is made to carry a row's old zone into users.timezone.
--
-- memorials.next_reminder_at (UTC instant) and memorials.next_anniversary_date (the solar
-- date of the anniversary that reminder belongs to) are derived in Go via domain/lunarcal,
-- in the same transaction as the create/update. They are NOT backfilled here: SQL cannot run
-- the lunar conversion, so every existing row with a reminder starts with next_* = NULL and
-- the reminder job's step J-2 plans it on the first run (AC39). That transient state is why
-- there is deliberately no "has reminder => has plan" CHECK.
--
-- Dropped: reminder_timezone (now users.timezone), add_to_os_reminder (the server no longer
-- stores the device intent — AC9/AC10 removed) and the two CHECKs that referenced them.
-- The all-or-none CHECK is recreated over the two remaining reminder columns only.
--
-- Idempotent: ADD COLUMN IF NOT EXISTS, DROP COLUMN IF EXISTS, DROP CONSTRAINT IF EXISTS and
-- guarded ADD CONSTRAINT in a DO block, so applying it twice only emits NOTICEs.
-- Depends on 0001 (users) and 0018 (memorials). Not edited: 0018.

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS timezone VARCHAR(64) NOT NULL DEFAULT 'Asia/Ho_Chi_Minh';

ALTER TABLE memorials
    ADD COLUMN IF NOT EXISTS next_reminder_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS next_anniversary_date DATE;

-- The old CHECKs name columns that are about to disappear; drop them by name first so the
-- recreated all-or-none constraint below can reuse its name.
ALTER TABLE memorials
    DROP CONSTRAINT IF EXISTS chk_memorials_os_needs_reminder,
    DROP CONSTRAINT IF EXISTS chk_memorials_reminder_all_or_none;

ALTER TABLE memorials
    DROP COLUMN IF EXISTS reminder_timezone,
    DROP COLUMN IF EXISTS add_to_os_reminder;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'memorials'::regclass
          AND conname = 'chk_memorials_reminder_all_or_none'
    ) THEN
        ALTER TABLE memorials
            ADD CONSTRAINT chk_memorials_reminder_all_or_none CHECK (
                (reminder_days_before IS NULL AND reminder_time IS NULL)
                OR
                (reminder_days_before IS NOT NULL AND reminder_time IS NOT NULL)
            );
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'memorials'::regclass
          AND conname = 'chk_memorials_plan_pair'
    ) THEN
        ALTER TABLE memorials
            ADD CONSTRAINT chk_memorials_plan_pair CHECK (
                (next_reminder_at IS NULL) = (next_anniversary_date IS NULL)
            );
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'memorials'::regclass
          AND conname = 'chk_memorials_plan_needs_reminder'
    ) THEN
        ALTER TABLE memorials
            ADD CONSTRAINT chk_memorials_plan_needs_reminder CHECK (
                next_reminder_at IS NULL OR reminder_days_before IS NOT NULL
            );
    END IF;
END $$;

-- The reminder job claims due rows ordered by next_reminder_at; a partial index keeps the
-- rows without a plan (the majority until step J-2 plans them) out of it.
CREATE INDEX IF NOT EXISTS idx_memorials_next_reminder
    ON memorials (next_reminder_at)
    WHERE next_reminder_at IS NOT NULL;
