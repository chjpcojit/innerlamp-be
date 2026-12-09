package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"chjpcoj.com.innerlamp/pkg/database"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

// memorialColumns is shared by every read so list and detail scan identically.
// reminder_time is formatted in SQL as "HH:MM", exactly the string the domain stores,
// instead of scanning a TIME value into a time.Time.
const memorialColumns = `id, user_id, full_name, relationship, death_calendar, death_date, death_day,
		death_month, death_leap_month, note, photo_object_key, reminder_days_before,
		to_char(reminder_time, 'HH24:MI'), next_reminder_at, next_anniversary_date, created_at, updated_at`

type memorialRepository struct {
	db      database.Database
	deleter domain.NotificationDeleter
}

// NewMemorialRepository returns the Postgres-backed domain.MemorialRepository.
// deleter is optional: when supplied, Delete removes the memorial's inbox rows in
// the same transaction (AC22, BR-MEM-12).
func NewMemorialRepository(db database.Database, deleters ...domain.NotificationDeleter) domain.MemorialRepository {
	var deleter domain.NotificationDeleter
	if len(deleters) > 0 {
		deleter = deleters[0]
	}
	return &memorialRepository{db: db, deleter: deleter}
}

// Create inserts m unless the user is at max memorials, in one transaction.
//
// The users row is locked first: that serializes concurrent Creates of the same
// user, so the count below cannot go stale between the check and the insert.
// Without the lock two requests at 99 memorials would both see 99 and both insert.
// The same lock read also yields the account time zone, so the reminder plan is
// computed against the zone this transaction commits with (AC34).
func (r *memorialRepository) Create(ctx context.Context, m *domain.Memorial, max int, plan domain.PlanFunc) (*domain.Memorial, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	timezone, err := lockUserTimezone(ctx, tx, m.UserID, "FOR UPDATE")
	if err != nil {
		return nil, err
	}

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM memorials WHERE user_id = $1`, m.UserID).Scan(&count); err != nil {
		return nil, fmt.Errorf("count memorials: %w", err)
	}
	if count >= max {
		return nil, domain.ErrMemorialLimitReached
	}

	reminder, err := reminderInTx(plan, m, timezone)
	if err != nil {
		return nil, err
	}

	days, rtime := reminderColumns(m.Reminder)
	row := tx.QueryRowContext(ctx, `
		INSERT INTO memorials
			(user_id, full_name, relationship, death_calendar, death_date, death_day, death_month,
			 death_leap_month, note, reminder_days_before, reminder_time, next_reminder_at, next_anniversary_date)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		RETURNING `+memorialColumns,
		m.UserID, m.FullName, string(m.Relationship), string(m.DeathCalendar), nullableTime(m.DeathDate),
		nullableInt(m.DeathDay), nullableInt(m.DeathMonth), nullableBool(m.DeathLeapMonth), nullableStringPtr(m.Note),
		days, rtime, planAt(reminder), planDate(reminder))
	created, err := scanMemorial(row)
	if err != nil {
		return nil, fmt.Errorf("insert memorial: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	return created, nil
}

// ListByUser returns the user's memorials, newest first.
func (r *memorialRepository) ListByUser(ctx context.Context, userID int64) ([]domain.Memorial, error) {
	rows, err := r.db.Query(ctx,
		`SELECT `+memorialColumns+` FROM memorials WHERE user_id = $1 ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("query memorials: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []domain.Memorial
	for rows.Next() {
		m, err := scanMemorial(rows)
		if err != nil {
			return nil, fmt.Errorf("scan memorial: %w", err)
		}
		out = append(out, *m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate memorials: %w", err)
	}
	return out, nil
}

// FindByIDAndUser returns the memorial or domain.ErrMemorialNotFound. Filtering
// on user_id here is what keeps another user's row unreadable.
func (r *memorialRepository) FindByIDAndUser(ctx context.Context, id, userID int64) (*domain.Memorial, error) {
	row := r.db.QueryRow(ctx,
		`SELECT `+memorialColumns+` FROM memorials WHERE id = $1 AND user_id = $2`, id, userID)
	m, err := scanMemorial(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrMemorialNotFound
		}
		return nil, fmt.Errorf("find memorial: %w", err)
	}
	return m, nil
}

// Update replaces the editable fields in one transaction: the account time zone
// is read FOR SHARE (a concurrent zone change waits for this write, and this
// write sees the zone it replaces), the plan is recomputed, then the row is
// updated. owner, created_at and photo are not in the SET list.
func (r *memorialRepository) Update(ctx context.Context, m *domain.Memorial, plan domain.PlanFunc) (*domain.Memorial, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	timezone, err := lockUserTimezone(ctx, tx, m.UserID, "FOR SHARE")
	if err != nil {
		return nil, err
	}
	reminder, err := reminderInTx(plan, m, timezone)
	if err != nil {
		return nil, err
	}

	days, rtime := reminderColumns(m.Reminder)
	row := tx.QueryRowContext(ctx, `
		UPDATE memorials SET
			full_name = $3, relationship = $4, death_calendar = $5, death_date = $6, death_day = $7,
			death_month = $8, death_leap_month = $9, note = $10, reminder_days_before = $11,
			reminder_time = $12, next_reminder_at = $13, next_anniversary_date = $14, updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING `+memorialColumns,
		m.ID, m.UserID, m.FullName, string(m.Relationship), string(m.DeathCalendar), nullableTime(m.DeathDate),
		nullableInt(m.DeathDay), nullableInt(m.DeathMonth), nullableBool(m.DeathLeapMonth), nullableStringPtr(m.Note),
		days, rtime, planAt(reminder), planDate(reminder))
	updated, err := scanMemorial(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrMemorialNotFound
		}
		return nil, fmt.Errorf("update memorial: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	return updated, nil
}

// ReplanUser recomputes next_* for every memorial of the user that has a
// reminder, in one transaction. Rows are read FOR UPDATE and planned with the
// zone read FOR SHARE at the start, so a concurrent zone change either waits or
// is planned against (Step T-3).
func (r *memorialRepository) ReplanUser(ctx context.Context, userID int64, plan domain.PlanFunc) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	timezone, err := lockUserTimezone(ctx, tx, userID, "FOR SHARE")
	if err != nil {
		return err
	}

	rows, err := tx.QueryContext(ctx, `SELECT `+memorialColumns+` FROM memorials
		WHERE user_id = $1 AND reminder_days_before IS NOT NULL FOR UPDATE`, userID)
	if err != nil {
		return fmt.Errorf("query memorials to replan: %w", err)
	}
	var items []*domain.Memorial
	for rows.Next() {
		m, err := scanMemorial(rows)
		if err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan memorial to replan: %w", err)
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate memorials to replan: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close memorials to replan: %w", err)
	}

	for _, m := range items {
		next, err := reminderInTx(plan, m, timezone)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE memorials
			SET next_reminder_at = $2, next_anniversary_date = $3 WHERE id = $1`,
			m.ID, planAt(next), planDate(next)); err != nil {
			return fmt.Errorf("replan memorial %d: %w", m.ID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// Delete removes the memorial or returns domain.ErrMemorialNotFound. When a
// notification deleter is wired, the memorial's inbox rows go in the same
// transaction (AC22: deleting an entry deletes its reminders).
func (r *memorialRepository) Delete(ctx context.Context, id, userID int64) (*string, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin delete memorial: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var key sql.NullString
	err = tx.QueryRowContext(ctx,
		`SELECT photo_object_key FROM memorials WHERE id = $1 AND user_id = $2 FOR UPDATE`,
		id, userID).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrMemorialNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lock memorial %d: %w", id, err)
	}
	if r.deleter != nil {
		if _, err := r.deleter.DeleteByTargetTx(ctx, tx, userID, "memorial", id); err != nil {
			return nil, fmt.Errorf("delete memorial %d notifications: %w", id, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM memorials WHERE id = $1 AND user_id = $2`, id, userID); err != nil {
		return nil, fmt.Errorf("delete memorial %d: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit delete memorial %d: %w", id, err)
	}
	if key.Valid {
		return &key.String, nil
	}
	return nil, nil
}

// SetPhotoKey replaces the photo key and returns the previous one. The row is
// locked first so two concurrent uploads cannot both read the same old key and
// leave one object undeleted.
func (r *memorialRepository) SetPhotoKey(ctx context.Context, id, userID int64, key *string) (*string, error) {
	var old sql.NullString
	err := r.db.QueryRow(ctx, `
		WITH old AS (
			SELECT photo_object_key FROM memorials
			WHERE id = $1 AND user_id = $2
			FOR UPDATE
		)
		UPDATE memorials m
		SET photo_object_key = $3, updated_at = now()
		FROM old
		WHERE m.id = $1 AND m.user_id = $2
		RETURNING old.photo_object_key`, id, userID, key).Scan(&old)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrMemorialNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("set memorial photo key: %w", err)
	}
	if old.Valid {
		return &old.String, nil
	}
	return nil, nil
}

// lockUserTimezone reads users.timezone under the requested row lock and returns
// it. It also serves as the per-user lock that serializes writes.
func lockUserTimezone(ctx context.Context, tx *sql.Tx, userID int64, lock string) (string, error) {
	var timezone string
	// lock is a package-internal constant ("FOR UPDATE"/"FOR SHARE"), never input.
	if err := tx.QueryRowContext(ctx,
		`SELECT timezone FROM users WHERE id = $1 `+lock, userID).Scan(&timezone); err != nil {
		return "", fmt.Errorf("lock user %d: %w", userID, err)
	}
	return timezone, nil
}

// reminderInTx loads the account zone and asks the use case for the plan. A
// memorial without a reminder has no plan (AC35).
func reminderInTx(plan domain.PlanFunc, m *domain.Memorial, timezone string) (*domain.ReminderPlan, error) {
	if m.Reminder == nil {
		return nil, nil
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, fmt.Errorf("load timezone %q: %w", timezone, err)
	}
	if plan == nil {
		return nil, errors.New("memorial: nil plan func with a reminder")
	}
	next, err := plan(m, loc)
	if err != nil {
		return nil, fmt.Errorf("plan memorial reminder: %w", err)
	}
	return next, nil
}

func scanMemorial(s rowScanner) (*domain.Memorial, error) {
	var (
		m                          domain.Memorial
		relationship, calendar     string
		deathDate                  sql.NullTime
		day, month                 sql.NullInt64
		leap                       sql.NullBool
		note, photoKey, remindTime sql.NullString
		remindDays                 sql.NullInt64
		nextAt, nextDate           sql.NullTime
	)
	if err := s.Scan(&m.ID, &m.UserID, &m.FullName, &relationship, &calendar, &deathDate, &day, &month, &leap,
		&note, &photoKey, &remindDays, &remindTime, &nextAt, &nextDate, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return nil, err
	}

	m.Relationship = domain.Relationship(relationship)
	m.DeathCalendar = domain.DeathCalendar(calendar)
	if deathDate.Valid {
		d := deathDate.Time
		m.DeathDate = &d
	}
	if day.Valid {
		v := int(day.Int64)
		m.DeathDay = &v
	}
	if month.Valid {
		v := int(month.Int64)
		m.DeathMonth = &v
	}
	if leap.Valid {
		v := leap.Bool
		m.DeathLeapMonth = &v
	}
	if note.Valid {
		m.Note = &note.String
	}
	if photoKey.Valid {
		m.PhotoObjectKey = &photoKey.String
	}
	if remindDays.Valid {
		m.Reminder = &domain.Reminder{DaysBefore: int(remindDays.Int64), Time: remindTime.String}
	}
	if nextAt.Valid && nextDate.Valid {
		m.Plan = &domain.ReminderPlan{
			At: nextAt.Time.UTC(),
			// DATE arrives at UTC midnight; normalise explicitly so the plan's
			// anniversary is always the same instant regardless of driver.
			AnniversaryDate: utcDate(nextDate.Time),
		}
	}
	return &m, nil
}

// reminderColumns splits a reminder into its two columns; nil → two NULLs.
func reminderColumns(rem *domain.Reminder) (days, at any) {
	if rem == nil {
		return nil, nil
	}
	return rem.DaysBefore, rem.Time
}

// planAt / planDate map a nil plan to NULL (AC35).
func planAt(p *domain.ReminderPlan) any {
	if p == nil {
		return nil
	}
	return p.At.UTC()
}

func planDate(p *domain.ReminderPlan) any {
	if p == nil {
		return nil
	}
	return utcDate(p.AnniversaryDate)
}

func utcDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func nullableTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

func nullableInt(i *int) any {
	if i == nil {
		return nil
	}
	return *i
}

func nullableBool(b *bool) any {
	if b == nil {
		return nil
	}
	return *b
}

func nullableStringPtr(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}
