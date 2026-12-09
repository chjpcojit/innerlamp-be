package repository

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"chjpcoj.com.innerlamp/pkg/database"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

func seedDueMemorial(t *testing.T, db database.Database, uid int64, key string,
	anniversary time.Time, dueAt time.Time, lead int) int64 {
	t.Helper()
	var id int64
	require.NoError(t, db.QueryRow(context.Background(), `INSERT INTO memorials
		(user_id, full_name, relationship, death_calendar, death_date,
		 reminder_days_before, reminder_time, next_reminder_at, next_anniversary_date)
		VALUES ($1, $2, 'FATHER', 'solar', '2015-03-04', $3, '07:00', $4, $5) RETURNING id`,
		uid, key, lead, dueAt, anniversary).Scan(&id))
	return id
}

func reminderDecision(notice *domain.MemorialReminderNotice, deliver bool) domain.DueHandler {
	return func(due domain.DueReminder) (domain.DueDecision, error) {
		next, err := domain.PlanReminder(&due.Memorial, due.Location, due.Memorial.Plan.At.Add(time.Hour),
			due.Memorial.Plan.AnniversaryDate.AddDate(0, 0, 1))
		if err != nil {
			return domain.DueDecision{}, err
		}
		return domain.DueDecision{Deliver: deliver, Notice: notice, Next: &next}, nil
	}
}

func TestMemorialReminderStore_PlanUnplanned(t *testing.T) {
	_, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	var withReminder int64
	require.NoError(t, db.QueryRow(ctx, `INSERT INTO memorials
		(user_id, full_name, relationship, death_calendar, death_date, reminder_days_before, reminder_time)
		VALUES ($1, 'planned', 'FATHER', 'solar', '2015-03-04', 1, '07:00') RETURNING id`, uid).Scan(&withReminder))
	// A row without a reminder has no plan and must be left alone.
	var other int64
	require.NoError(t, db.QueryRow(ctx, `INSERT INTO memorials
		(user_id, full_name, relationship, death_calendar, death_day, death_month, death_leap_month)
		VALUES ($1, 'no reminder', 'OTHER', 'lunar', 15, 10, false) RETURNING id`, uid).Scan(&other))

	store := NewMemorialReminderStore(db, NewNotificationWriter(db))
	plan := func(m *domain.Memorial, loc *time.Location) (*domain.ReminderPlan, error) {
		next := time.Date(2027, 3, 4, 0, 0, 0, 0, loc)
		return &domain.ReminderPlan{At: next, AnniversaryDate: time.Date(2027, 3, 4, 0, 0, 0, 0, time.UTC)}, nil
	}
	n, failed, err := store.PlanUnplanned(ctx, 10, nil, plan)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Empty(t, failed)

	var at time.Time
	var date time.Time
	require.NoError(t, db.QueryRow(ctx, `SELECT next_reminder_at, next_anniversary_date FROM memorials WHERE id = $1`,
		withReminder).Scan(&at, &date))
	assert.Equal(t, "2027-03-04", date.Format("2006-01-02"))

	n, failed, err = store.PlanUnplanned(ctx, 10, nil, plan)
	require.NoError(t, err)
	assert.Zero(t, n, "a planned row is not planned again")
	assert.Empty(t, failed)
}

func TestMemorialReminderStore_ProcessNextDue(t *testing.T) {
	_, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	now := time.Now().UTC()
	anniversary := now.Truncate(24*time.Hour).AddDate(0, 0, -1) // yesterday, late
	id := seedDueMemorial(t, db, uid, "Ông", anniversary, now.Add(-time.Hour), 1)

	writer := NewNotificationWriter(db)
	store := NewMemorialReminderStore(db, writer)
	notice := &domain.MemorialReminderNotice{
		UserID: uid, MemorialID: id, Title: "Sổ giỗ", Body: "Còn 0 ngày",
		AnniversaryDate: anniversary, IdempotencyKey: "memorial:" + itoa(id) + ":" + anniversary.Format("2006-01-02"),
	}

	outcome, err := store.ProcessNextDue(ctx, now, nil, reminderDecision(notice, true))
	require.NoError(t, err)
	assert.Equal(t, domain.DueSent, outcome.Result)
	assert.Equal(t, id, outcome.MemorialID)
	assert.NotZero(t, outcome.NotificationID)

	var count int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1`, uid).Scan(&count))
	assert.Equal(t, 1, count)

	// The plan rolled forward: this row is no longer due.
	outcome, err = store.ProcessNextDue(ctx, now, nil, reminderDecision(notice, true))
	require.NoError(t, err)
	assert.Equal(t, domain.DueNone, outcome.Result)

	// The same key again (a rerun with the old plan restored) is already_sent,
	// no second row, plan still rolls (AC42).
	_, err = db.Exec(ctx, `UPDATE memorials SET next_reminder_at = $2, next_anniversary_date = $3
		WHERE id = $1`, id, now.Add(-time.Hour), anniversary)
	require.NoError(t, err)
	outcome, err = store.ProcessNextDue(ctx, now, nil, reminderDecision(notice, true))
	require.NoError(t, err)
	assert.Equal(t, domain.DueAlreadySent, outcome.Result)
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1`, uid).Scan(&count))
	assert.Equal(t, 1, count)
}

func TestMemorialReminderStore_ConcurrentClaimsDoNotOverlap(t *testing.T) {
	_, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	now := time.Now().UTC()
	id := seedDueMemorial(t, db, uid, "Ông", now.AddDate(0, 0, -1), now.Add(-time.Hour), 1)

	sqlDB, err := db.GetSQLDB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(10)
	store := NewMemorialReminderStore(db, NewNotificationWriter(db))
	locked := make(chan struct{})
	release := make(chan struct{})
	slow := func(due domain.DueReminder) (domain.DueDecision, error) {
		close(locked)
		<-release
		return reminderDecision(nil, false)(due) // skipped-late is enough to commit
	}

	var first domain.DueOutcome
	var firstErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		first, firstErr = store.ProcessNextDue(ctx, now, nil, slow)
	}()
	<-locked

	second, secondErr := store.ProcessNextDue(ctx, now, nil, reminderDecision(nil, false))
	require.NoError(t, secondErr)
	assert.Equal(t, domain.DueNone, second.Result, "SKIP LOCKED leaves the locked row alone")

	close(release)
	wg.Wait()
	require.NoError(t, firstErr)
	assert.Equal(t, domain.DueSkippedLate, first.Result)
	assert.Equal(t, id, first.MemorialID)
}

func TestMemorialReminderStore_InsertFailureRollsBackPlan(t *testing.T) {
	_, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	now := time.Now().UTC()
	anniversary := now.Truncate(24*time.Hour).AddDate(0, 0, -1)
	id := seedDueMemorial(t, db, uid, "Ông", anniversary, now.Add(-time.Hour), 1)

	store := NewMemorialReminderStore(db, NewNotificationWriter(db))
	// A blank body fails NewNotification.Validate inside InsertTx, so the whole
	// per-entry transaction must roll back: no notification, plan unchanged.
	bad := &domain.MemorialReminderNotice{UserID: uid, MemorialID: id, Title: "x", Body: " ",
		AnniversaryDate: anniversary, IdempotencyKey: "k"}
	outcome, err := store.ProcessNextDue(ctx, now, nil, reminderDecision(bad, true))
	require.Error(t, err)
	assert.Equal(t, domain.DueFailed, outcome.Result)

	var count int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1`, uid).Scan(&count))
	assert.Zero(t, count)
	var stillDue bool
	require.NoError(t, db.QueryRow(ctx, `SELECT next_reminder_at <= $2 FROM memorials WHERE id = $1`,
		id, now).Scan(&stillDue))
	assert.True(t, stillDue, "the plan stays due for the next run")
}

func TestMemorialReminderStore_DeletedWhileLockedIsGoneNextRun(t *testing.T) {
	_, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	now := time.Now().UTC()
	id := seedDueMemorial(t, db, uid, "Ông", now.AddDate(0, 0, -1), now.Add(-time.Hour), 1)
	sqlDB, err := db.GetSQLDB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(10)
	store := NewMemorialReminderStore(db, NewNotificationWriter(db))

	locked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := store.ProcessNextDue(ctx, now, nil, func(due domain.DueReminder) (domain.DueDecision, error) {
			close(locked)
			<-release
			return reminderDecision(nil, false)(due)
		})
		done <- err
	}()
	<-locked

	deleted := make(chan error, 1)
	go func() {
		_, err := db.Exec(ctx, `DELETE FROM memorials WHERE id = $1`, id)
		deleted <- err
	}()
	time.Sleep(100 * time.Millisecond) // let the DELETE queue behind the row lock
	close(release)
	require.NoError(t, <-done)
	require.NoError(t, <-deleted)

	outcome, err := store.ProcessNextDue(ctx, now, nil, reminderDecision(nil, false))
	require.NoError(t, err)
	assert.Equal(t, domain.DueNone, outcome.Result)
}

func TestMemorialReminderStore_OverdueCount(t *testing.T) {
	_, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	now := time.Now().UTC()
	seedDueMemorial(t, db, uid, "old", now.AddDate(0, 0, -2), now.Add(-2*time.Hour), 1)
	seedDueMemorial(t, db, uid, "fresh", now.AddDate(0, 0, 1), now.Add(-10*time.Minute), 1)

	store := NewMemorialReminderStore(db, NewNotificationWriter(db))
	n, err := store.OverdueCount(ctx, now.Add(-time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}

func itoa(i int64) string { return strconv.FormatInt(i, 10) }

// TestMemorialDeleteRemovesNotifications — AC22/BR-MEM-12: deleting an entry
// deletes its inbox reminders in the same transaction, and leaves other
// targets alone.
func TestMemorialDeleteRemovesNotifications(t *testing.T) {
	db := connectTestDB(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	now := time.Now().UTC()
	id := seedDueMemorial(t, db, uid, "Ông", now.AddDate(0, 0, -1), now.Add(-time.Hour), 1)

	writer := NewNotificationWriter(db)
	repo := NewMemorialRepository(db, writer)
	target := "memorial"
	date := now.Truncate(24 * time.Hour)
	for _, n := range []struct {
		key    string
		target int64
	}{{"memorial:" + itoa(id) + ":a", id}, {"other-target", id + 100}} {
		tx, err := db.Begin(ctx)
		require.NoError(t, err)
		_, _, err = writer.InsertTx(ctx, tx, domain.NewNotification{
			UserID: uid, Type: domain.NotificationTypeMemorialReminder, Title: "Sổ giỗ", Body: "x",
			TargetType: &target, TargetID: &n.target, TargetDate: &date, IdempotencyKey: n.key,
		})
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
	}

	_, err := repo.Delete(ctx, id, uid)
	require.NoError(t, err)

	var left int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1`, uid).Scan(&left))
	assert.Equal(t, 1, left, "only the other target's notification remains")
}

func TestMemorialReminderStore_PlanUnplannedSkipsOneBadRow(t *testing.T) {
	_, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	ctx2 := context.Background()
	_ = ctx2
	var badID, goodID int64
	require.NoError(t, db.QueryRow(ctx, `INSERT INTO memorials
		(user_id, full_name, relationship, death_calendar, death_date, reminder_days_before, reminder_time)
		VALUES ($1, 'bad', 'FATHER', 'solar', '2015-03-04', 1, '07:00') RETURNING id`, uid).Scan(&badID))
	require.NoError(t, db.QueryRow(ctx, `INSERT INTO memorials
		(user_id, full_name, relationship, death_calendar, death_date, reminder_days_before, reminder_time)
		VALUES ($1, 'good', 'FATHER', 'solar', '2015-03-05', 1, '07:00') RETURNING id`, uid).Scan(&goodID))

	store := NewMemorialReminderStore(db, NewNotificationWriter(db))
	plan := func(m *domain.Memorial, loc *time.Location) (*domain.ReminderPlan, error) {
		if m.ID == badID {
			return nil, errors.New("bad row")
		}
		next := time.Date(2027, 3, 5, 0, 0, 0, 0, loc)
		return &domain.ReminderPlan{At: next, AnniversaryDate: time.Date(2027, 3, 5, 0, 0, 0, 0, time.UTC)}, nil
	}
	planned, failed, err := store.PlanUnplanned(ctx, 10, nil, plan)
	require.NoError(t, err)
	assert.Equal(t, 1, planned)
	assert.Equal(t, []int64{badID}, failed)

	// The failed row is excluded on the next batch and does not block it.
	planned, failed, err = store.PlanUnplanned(ctx, 10, failed, plan)
	require.NoError(t, err)
	assert.Zero(t, planned)
	assert.Empty(t, failed)

	var at time.Time
	require.NoError(t, db.QueryRow(ctx, `SELECT next_reminder_at FROM memorials WHERE id = $1`, goodID).Scan(&at))
	assert.False(t, at.IsZero())
}
