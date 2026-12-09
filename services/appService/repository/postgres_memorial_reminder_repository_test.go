package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"chjpcoj.com.innerlamp/services/appService/domain"
)

// fixedPlan returns the same plan for every row; tests only need a stable value.
func fixedPlan(t *testing.T) domain.PlanFunc {
	t.Helper()
	return func(m *domain.Memorial, loc *time.Location) (*domain.ReminderPlan, error) {
		return &domain.ReminderPlan{
			At:              time.Date(2026, 11, 9, 0, 30, 0, 0, time.UTC),
			AnniversaryDate: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC),
		}, nil
	}
}

func memorialWithReminder(userID int64, name string) *domain.Memorial {
	m := fullDateMemorial(userID, name)
	m.Reminder = &domain.Reminder{DaysBefore: 1, Time: "07:00"}
	return m
}

// TestMemorialRepository_ReadsLegacyReminder — a row written before v4.0 can
// still hold any lead in 0..30 and any HH:mm; reads must return it unchanged
// (AC17a) and leave next_* NULL until step J-2 plans it (AC39).
func TestMemorialRepository_ReadsLegacyReminder(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	var id int64
	err := db.QueryRow(ctx, `INSERT INTO memorials
		(user_id, full_name, relationship, death_calendar, death_day, death_month, death_leap_month,
		 reminder_days_before, reminder_time)
		VALUES ($1, 'Cụ', 'OTHER', 'lunar', 15, 10, false, 14, '07:30') RETURNING id`, uid).Scan(&id)
	require.NoError(t, err)

	got, err := repo.FindByIDAndUser(ctx, id, uid)
	require.NoError(t, err)
	require.NotNil(t, got.Reminder)
	assert.Equal(t, domain.Reminder{DaysBefore: 14, Time: "07:30"}, *got.Reminder)
	assert.Nil(t, got.Plan, "pre-v4.0 row starts unplanned")
}

// TestMemorialRepository_Create_WritesPlanInTx — Create reads the account zone
// and stores the plan returned by the use case in the same transaction.
func TestMemorialRepository_Create_WritesPlanInTx(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	_, err := db.Exec(ctx, `UPDATE users SET timezone = 'America/Los_Angeles' WHERE id = $1`, uid)
	require.NoError(t, err)

	var seenZone string
	plan := func(m *domain.Memorial, loc *time.Location) (*domain.ReminderPlan, error) {
		seenZone = loc.String()
		return fixedPlan(t)(m, loc)
	}
	created, err := repo.Create(ctx, memorialWithReminder(uid, "Ông"), 100, plan)
	require.NoError(t, err)
	assert.Equal(t, "America/Los_Angeles", seenZone, "plan uses users.timezone (AC38)")
	require.NotNil(t, created.Plan)
	assert.Equal(t, "2026-11-23", created.Plan.AnniversaryDate.Format("2006-01-02"))
	assert.True(t, created.Plan.At.Equal(time.Date(2026, 11, 9, 0, 30, 0, 0, time.UTC)))

	var storedDate time.Time
	var storedAt time.Time
	err = db.QueryRow(ctx, `SELECT next_reminder_at, next_anniversary_date FROM memorials WHERE id = $1`, created.ID).
		Scan(&storedAt, &storedDate)
	require.NoError(t, err)
	assert.Equal(t, "2026-11-23", storedDate.Format("2006-01-02"))
	assert.True(t, storedAt.Equal(created.Plan.At))
}

// TestMemorialRepository_Create_PlanErrorRollsBack — a failing plan must leave
// no row behind: the insert is in the same transaction (Step C-3).
func TestMemorialRepository_Create_PlanErrorRollsBack(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	boom := errors.New("plan failed")
	_, err := repo.Create(ctx, memorialWithReminder(uid, "Ông"), 100,
		func(*domain.Memorial, *time.Location) (*domain.ReminderPlan, error) { return nil, boom })
	require.ErrorIs(t, err, boom)

	var count int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM memorials WHERE user_id = $1`, uid).Scan(&count))
	assert.Zero(t, count, "rollback leaves no row")
}

// TestMemorialRepository_Update_ClearsPlanWhenReminderRemoved — reminder: null
// stores two NULLs for next_* (AC35).
func TestMemorialRepository_Update_ClearsPlanWhenReminderRemoved(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	created, err := repo.Create(ctx, memorialWithReminder(uid, "Ông"), 100, fixedPlan(t))
	require.NoError(t, err)

	upd := fullDateMemorial(uid, "Ông")
	upd.ID = created.ID
	upd.Reminder = nil
	got, err := repo.Update(ctx, upd, fixedPlan(t))
	require.NoError(t, err)
	assert.Nil(t, got.Reminder)
	assert.Nil(t, got.Plan)

	var at, date any
	require.NoError(t, db.QueryRow(ctx,
		`SELECT next_reminder_at, next_anniversary_date FROM memorials WHERE id = $1`, created.ID).Scan(&at, &date))
	assert.Nil(t, at)
	assert.Nil(t, date)
}

// TestMemorialRepository_ReplanUser — recomputes every reminded row of one user
// in one transaction and leaves rows without a reminder alone (Step T-3).
func TestMemorialRepository_ReplanUser(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	other := insertUser(t, db, "0900000002", "b@example.com")

	first, err := repo.Create(ctx, memorialWithReminder(uid, "Một"), 100, fixedPlan(t))
	require.NoError(t, err)
	second, err := repo.Create(ctx, memorialWithReminder(uid, "Hai"), 100, fixedPlan(t))
	require.NoError(t, err)
	noReminder, err := repo.Create(ctx, fullDateMemorial(uid, "Ba"), 100, fixedPlan(t))
	require.NoError(t, err)
	otherUser, err := repo.Create(ctx, memorialWithReminder(other, "Người khác"), 100, fixedPlan(t))
	require.NoError(t, err)

	next := time.Date(2027, 11, 12, 0, 0, 0, 0, time.UTC)
	plan := func(*domain.Memorial, *time.Location) (*domain.ReminderPlan, error) {
		return &domain.ReminderPlan{
			At:              next,
			AnniversaryDate: time.Date(2027, 11, 13, 0, 0, 0, 0, time.UTC),
		}, nil
	}
	require.NoError(t, repo.ReplanUser(ctx, uid, plan))

	for _, id := range []int64{first.ID, second.ID} {
		got, err := repo.FindByIDAndUser(ctx, id, uid)
		require.NoError(t, err)
		require.NotNil(t, got.Plan)
		assert.True(t, got.Plan.At.Equal(next), "reminded row replanned")
	}
	got, err := repo.FindByIDAndUser(ctx, noReminder.ID, uid)
	require.NoError(t, err)
	assert.Nil(t, got.Plan, "no reminder stays unplanned")
	got, err = repo.FindByIDAndUser(ctx, otherUser.ID, other)
	require.NoError(t, err)
	assert.True(t, got.Plan.At.Equal(time.Date(2026, 11, 9, 0, 30, 0, 0, time.UTC)), "other user untouched")

	// A plan failure rolls the whole batch back: nothing moved.
	before, err := repo.FindByIDAndUser(ctx, first.ID, uid)
	require.NoError(t, err)
	boom := errors.New("boom")
	err = repo.ReplanUser(ctx, uid, func(*domain.Memorial, *time.Location) (*domain.ReminderPlan, error) {
		return nil, boom
	})
	require.ErrorIs(t, err, boom)
	after, err := repo.FindByIDAndUser(ctx, first.ID, uid)
	require.NoError(t, err)
	require.NotNil(t, after.Plan)
	assert.True(t, after.Plan.At.Equal(before.Plan.At), "rollback keeps the previous plan")
}

// TestMemorialRepository_PlanConstraints — the three v4.0 CHECKs reject a plan
// that does not belong to a reminder or is half written.
func TestMemorialRepository_PlanConstraints(t *testing.T) {
	_, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	cases := []struct {
		name string
		sql  string
	}{
		{
			name: "plan without a reminder",
			sql: `INSERT INTO memorials (user_id, full_name, relationship, death_calendar, death_day, death_month,
				death_leap_month, next_reminder_at, next_anniversary_date)
				VALUES ($1, 'X', 'OTHER', 'lunar', 15, 10, false, now(), current_date)`,
		},
		{
			name: "half a plan pair",
			sql: `INSERT INTO memorials (user_id, full_name, relationship, death_calendar, death_day, death_month,
				death_leap_month, reminder_days_before, reminder_time, next_reminder_at)
				VALUES ($1, 'Y', 'OTHER', 'lunar', 15, 10, false, 1, '07:00', now())`,
		},
		{
			name: "half a reminder",
			sql: `INSERT INTO memorials (user_id, full_name, relationship, death_calendar, death_day, death_month,
				death_leap_month, reminder_days_before)
				VALUES ($1, 'Z', 'OTHER', 'lunar', 15, 10, false, 1)`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := db.Exec(ctx, c.sql, uid)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "chk_memorials_")
		})
	}
}

// TestMemorialRepository_Create_DefaultsToVietnamZone — AC38: a user who never
// reported a time zone is planned in Asia/Ho_Chi_Minh, the column default.
func TestMemorialRepository_Create_DefaultsToVietnamZone(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	var zone string
	plan := func(m *domain.Memorial, loc *time.Location) (*domain.ReminderPlan, error) {
		zone = loc.String()
		return fixedPlan(t)(m, loc)
	}
	_, err := repo.Create(ctx, memorialWithReminder(uid, "Ông"), 100, plan)
	require.NoError(t, err)
	assert.Equal(t, "Asia/Ho_Chi_Minh", zone)
}
