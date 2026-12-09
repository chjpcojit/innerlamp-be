package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"

	"chjpcoj.com.innerlamp/pkg/database"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

// reminderColumns is the subset the job needs: plan inputs plus the account
// zone. It deliberately does not select full_name or note (no PII in this path).
const jobReminderColumns = `m.id, m.user_id, m.relationship, m.death_calendar, m.death_date,
	m.death_day, m.death_month, m.death_leap_month, m.reminder_days_before,
	to_char(m.reminder_time, 'HH24:MI'), m.next_reminder_at, m.next_anniversary_date, u.timezone`

type memorialReminderStore struct {
	db     database.Database
	writer domain.NotificationWriter
}

// NewMemorialReminderStore wires the job's persistence adapter. writer is the
// notification producer port; its InsertTx shares the per-row transaction.
func NewMemorialReminderStore(db database.Database, writer domain.NotificationWriter) domain.MemorialReminderStore {
	return &memorialReminderStore{db: db, writer: writer}
}

func (s *memorialReminderStore) PlanUnplanned(ctx context.Context, limit int, exclude []int64, plan domain.PlanFunc) (int, []int64, error) {
	if exclude == nil {
		exclude = []int64{}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, nil, fmt.Errorf("begin plan batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `SELECT `+jobReminderColumns+`
		FROM memorials m JOIN users u ON u.id = m.user_id
		WHERE m.reminder_days_before IS NOT NULL AND m.next_reminder_at IS NULL
		  AND m.id <> ALL(COALESCE($2::bigint[], ARRAY[]::bigint[]))
		ORDER BY m.id LIMIT $1 FOR UPDATE OF m SKIP LOCKED`, limit, pq.Array(exclude))
	if err != nil {
		return 0, nil, fmt.Errorf("query unplanned memorials: %w", err)
	}
	type pendingPlan struct {
		m  *domain.Memorial
		tz string
	}
	var items []pendingPlan
	for rows.Next() {
		m, tz, err := scanReminder(rows)
		if err != nil {
			_ = rows.Close()
			return 0, nil, fmt.Errorf("scan unplanned memorial: %w", err)
		}
		items = append(items, pendingPlan{m: m, tz: tz})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, nil, fmt.Errorf("iterate unplanned memorials: %w", err)
	}
	if err := rows.Close(); err != nil {
		return 0, nil, fmt.Errorf("close unplanned memorials: %w", err)
	}
	if len(items) == 0 {
		if err := tx.Commit(); err != nil {
			return 0, nil, fmt.Errorf("commit empty plan batch: %w", err)
		}
		return 0, nil, nil
	}

	var failed []int64
	plannedCount := 0
	for _, it := range items {
		next, err := planForMemorial(plan, it.m, it.tz)
		if err != nil || next == nil {
			// One bad row must not block the batch: count it, exclude it from the
			// next batch, and commit the rows that planned.
			failed = append(failed, it.m.ID)
			continue
		}
		plannedCount++
		if _, err := tx.ExecContext(ctx, `UPDATE memorials
			SET next_reminder_at = $2, next_anniversary_date = $3 WHERE id = $1`,
			it.m.ID, next.At.UTC(), utcDate(next.AnniversaryDate)); err != nil {
			return 0, failed, fmt.Errorf("store plan for memorial %d: %w", it.m.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, failed, fmt.Errorf("commit plan batch: %w", err)
	}
	return plannedCount, failed, nil
}

func (s *memorialReminderStore) ProcessNextDue(ctx context.Context, now time.Time, exclude []int64, handle domain.DueHandler) (domain.DueOutcome, error) {
	var outcome domain.DueOutcome
	if exclude == nil {
		exclude = []int64{}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return outcome, fmt.Errorf("begin due transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, `SELECT `+jobReminderColumns+`
		FROM memorials m JOIN users u ON u.id = m.user_id
		WHERE m.next_reminder_at <= $1 AND m.id <> ALL(COALESCE($2::bigint[], ARRAY[]::bigint[]))
		ORDER BY m.next_reminder_at, m.id LIMIT 1 FOR UPDATE OF m SKIP LOCKED`,
		now, pq.Array(exclude))
	m, tz, err := scanReminder(row)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.Commit(); err != nil {
			return outcome, fmt.Errorf("commit empty due transaction: %w", err)
		}
		outcome.Result = domain.DueNone
		return outcome, nil
	}
	if err != nil {
		return outcome, fmt.Errorf("load due memorial: %w", err)
	}
	outcome.MemorialID = m.ID

	loc, err := time.LoadLocation(tz)
	if err != nil {
		return outcome, fmt.Errorf("load zone %q: %w", tz, err)
	}
	decision, err := handle(domain.DueReminder{Memorial: *m, Location: loc})
	if err != nil {
		outcome.Result = domain.DueFailed
		return outcome, fmt.Errorf("handle memorial %d: %w", m.ID, err)
	}
	if decision.Next == nil {
		outcome.Result = domain.DueFailed
		return outcome, fmt.Errorf("handle memorial %d: no next plan", m.ID)
	}

	if decision.Deliver {
		if decision.Notice == nil {
			outcome.Result = domain.DueFailed
			return outcome, fmt.Errorf("handle memorial %d: deliver without a notice", m.ID)
		}
		targetID := m.ID
		date := utcDate(decision.Notice.AnniversaryDate)
		id, created, err := s.writer.InsertTx(ctx, tx, domain.NewNotification{
			UserID:         decision.Notice.UserID,
			Type:           domain.NotificationTypeMemorialReminder,
			Title:          decision.Notice.Title,
			Body:           decision.Notice.Body,
			TargetType:     strPtrValue("memorial"),
			TargetID:       &targetID,
			TargetDate:     &date,
			IdempotencyKey: decision.Notice.IdempotencyKey,
		})
		if err != nil {
			outcome.Result = domain.DueFailed
			return outcome, fmt.Errorf("write notification for memorial %d: %w", m.ID, err)
		}
		outcome.NotificationID = id
		if created {
			outcome.Result = domain.DueSent
		} else {
			outcome.Result = domain.DueAlreadySent
		}
	} else {
		outcome.Result = domain.DueSkippedLate
	}

	if _, err := tx.ExecContext(ctx, `UPDATE memorials
		SET next_reminder_at = $2, next_anniversary_date = $3 WHERE id = $1`,
		m.ID, decision.Next.At.UTC(), utcDate(decision.Next.AnniversaryDate)); err != nil {
		outcome.Result = domain.DueFailed
		return outcome, fmt.Errorf("roll plan for memorial %d: %w", m.ID, err)
	}
	if err := tx.Commit(); err != nil {
		outcome.Result = domain.DueFailed
		return outcome, fmt.Errorf("commit due memorial %d: %w", m.ID, err)
	}
	return outcome, nil
}

func (s *memorialReminderStore) OverdueCount(ctx context.Context, before time.Time) (int, error) {
	var n int
	if err := s.db.QueryRow(ctx,
		`SELECT count(*) FROM memorials WHERE next_reminder_at < $1`, before).Scan(&n); err != nil {
		return 0, fmt.Errorf("count overdue reminders: %w", err)
	}
	return n, nil
}

// scanReminder reads the job's column subset. The returned zone is "" when the
// caller does not need it (PlanUnplanned loads the zone per row itself).
func scanReminder(s rowScanner) (*domain.Memorial, string, error) {
	var (
		m                      domain.Memorial
		relationship, calendar string
		deathDate              sql.NullTime
		day, month, days       sql.NullInt64
		leap                   sql.NullBool
		remindTime             sql.NullString
		nextAt, nextDate       sql.NullTime
		timezone               string
	)
	if err := s.Scan(&m.ID, &m.UserID, &relationship, &calendar, &deathDate, &day, &month, &leap,
		&days, &remindTime, &nextAt, &nextDate, &timezone); err != nil {
		return nil, "", err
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
	if days.Valid {
		m.Reminder = &domain.Reminder{DaysBefore: int(days.Int64), Time: remindTime.String}
	}
	if nextAt.Valid && nextDate.Valid {
		m.Plan = &domain.ReminderPlan{At: nextAt.Time.UTC(), AnniversaryDate: utcDate(nextDate.Time)}
	}
	return &m, timezone, nil
}

// planForMemorial loads the zone and calls the use case's plan closure.
func planForMemorial(plan domain.PlanFunc, m *domain.Memorial, timezone string) (*domain.ReminderPlan, error) {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, fmt.Errorf("load zone %q: %w", timezone, err)
	}
	return plan(m, loc)
}

func strPtrValue(s string) *string { return &s }
