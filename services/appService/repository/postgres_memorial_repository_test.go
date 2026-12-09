package repository

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"chjpcoj.com.innerlamp/pkg/database"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

// nilPlan leaves next_* NULL; tests that do not exercise planning use it.
func nilPlan(*domain.Memorial, *time.Location) (*domain.ReminderPlan, error) { return nil, nil }

func intp(i int) *int       { return &i }
func boolp(b bool) *bool    { return &b }
func strp(s string) *string { return &s }

func fullDateMemorial(userID int64, name string) *domain.Memorial {
	d := time.Date(2015, 3, 4, 0, 0, 0, 0, time.UTC)
	return &domain.Memorial{
		UserID: userID, FullName: name, Relationship: domain.RelationshipFather,
		DeathCalendar: domain.DeathCalendarSolar, DeathDate: &d,
	}
}

func newMemorialRepo(t *testing.T) (domain.MemorialRepository, database.Database) {
	t.Helper()
	db := connectTestDB(t)
	return NewMemorialRepository(db), db
}

func TestMemorialRepository_CreateAndFind_FullDate(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	in := fullDateMemorial(uid, "Nguyễn Văn A")
	in.DeathCalendar = domain.DeathCalendarLunar // typed as lunar, stored as the solar date
	in.Note = strp("nhớ ơn")
	in.Reminder = &domain.Reminder{DaysBefore: 3, Time: "07:30"}

	created, err := repo.Create(ctx, in, 100, nilPlan)
	require.NoError(t, err)
	assert.NotZero(t, created.ID)
	assert.False(t, created.CreatedAt.IsZero())

	got, err := repo.FindByIDAndUser(ctx, created.ID, uid)
	require.NoError(t, err)
	assert.Equal(t, uid, got.UserID)
	assert.Equal(t, "Nguyễn Văn A", got.FullName)
	assert.Equal(t, domain.RelationshipFather, got.Relationship)
	assert.Equal(t, domain.DeathCalendarLunar, got.DeathCalendar)
	require.NotNil(t, got.DeathDate)
	assert.Equal(t, "2015-03-04", got.DeathDate.Format(time.DateOnly))
	assert.Nil(t, got.DeathDay)
	assert.Nil(t, got.DeathMonth)
	assert.Nil(t, got.DeathLeapMonth, "year known: partial fields round-trip as nil")
	assert.Equal(t, "nhớ ơn", *got.Note)
	assert.Nil(t, got.PhotoObjectKey)
	assert.Equal(t, domain.Reminder{DaysBefore: 3, Time: "07:30"}, *got.Reminder)
}

func TestMemorialRepository_CreateAndFind_PartialDate(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	in := &domain.Memorial{
		UserID: uid, FullName: "Bà ngoại", Relationship: domain.RelationshipGrandmotherMaternal,
		DeathCalendar: domain.DeathCalendarLunar, DeathDay: intp(15), DeathMonth: intp(7), DeathLeapMonth: boolp(true),
	}
	created, err := repo.Create(ctx, in, 100, nilPlan)
	require.NoError(t, err)

	got, err := repo.FindByIDAndUser(ctx, created.ID, uid)
	require.NoError(t, err)
	assert.Nil(t, got.DeathDate, "year unknown: no solar date")
	assert.Equal(t, 15, *got.DeathDay)
	assert.Equal(t, 7, *got.DeathMonth)
	assert.True(t, *got.DeathLeapMonth)
	assert.Nil(t, got.Note, "no note round-trips as nil")
	assert.Nil(t, got.Reminder, "no reminder round-trips as nil")
	assert.Nil(t, got.Plan, "no reminder has no plan")
}

func TestMemorialRepository_FindByIDAndUser_NotFound(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	owner := insertUser(t, db, "0900000001", "a@example.com")
	other := insertUser(t, db, "0900000002", "b@example.com")
	created, err := repo.Create(ctx, fullDateMemorial(owner, "A"), 100, nilPlan)
	require.NoError(t, err)

	_, err = repo.FindByIDAndUser(ctx, created.ID+1000, owner)
	assert.ErrorIs(t, err, domain.ErrMemorialNotFound, "no such id")

	_, err = repo.FindByIDAndUser(ctx, created.ID, other)
	assert.ErrorIs(t, err, domain.ErrMemorialNotFound, "someone else's row looks exactly like a missing one")
}

func TestMemorialRepository_ListByUser(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	owner := insertUser(t, db, "0900000001", "a@example.com")
	other := insertUser(t, db, "0900000002", "b@example.com")

	first, err := repo.Create(ctx, fullDateMemorial(owner, "first"), 100, nilPlan)
	require.NoError(t, err)
	second, err := repo.Create(ctx, fullDateMemorial(owner, "second"), 100, nilPlan)
	require.NoError(t, err)
	_, err = repo.Create(ctx, fullDateMemorial(other, "not mine"), 100, nilPlan)
	require.NoError(t, err)

	got, err := repo.ListByUser(ctx, owner)
	require.NoError(t, err)
	require.Len(t, got, 2, "only the owner's rows")
	assert.Equal(t, second.ID, got[0].ID, "newest first")
	assert.Equal(t, first.ID, got[1].ID)

	none, err := repo.ListByUser(ctx, insertUser(t, db, "0900000003", "c@example.com"))
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestMemorialRepository_Update(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	owner := insertUser(t, db, "0900000001", "a@example.com")
	other := insertUser(t, db, "0900000002", "b@example.com")
	created, err := repo.Create(ctx, fullDateMemorial(owner, "Old name"), 100, nilPlan)
	require.NoError(t, err)
	// Put a photo key in place directly: Update must not touch it.
	_, err = db.Exec(ctx, `UPDATE memorials SET photo_object_key = 'k' WHERE id = $1`, created.ID)
	require.NoError(t, err)

	t.Run("owner replaces the editable fields", func(t *testing.T) {
		upd := &domain.Memorial{
			ID: created.ID, UserID: owner, FullName: "New name", Relationship: domain.RelationshipMother,
			DeathCalendar: domain.DeathCalendarLunar, DeathDay: intp(1), DeathMonth: intp(1), DeathLeapMonth: boolp(false),
			Note:     strp("n"),
			Reminder: &domain.Reminder{DaysBefore: 0, Time: "07:00"},
		}
		got, err := repo.Update(ctx, upd, nilPlan)

		require.NoError(t, err)
		assert.Equal(t, "New name", got.FullName)
		assert.Equal(t, domain.RelationshipMother, got.Relationship)
		assert.Nil(t, got.DeathDate, "switched to the year-unknown form")
		assert.Equal(t, 1, *got.DeathDay)
		assert.Equal(t, domain.Reminder{DaysBefore: 0, Time: "07:00"}, *got.Reminder)
		assert.Equal(t, owner, got.UserID)
		assert.True(t, got.CreatedAt.Equal(created.CreatedAt), "created_at is not touched")
		assert.False(t, got.UpdatedAt.Before(created.UpdatedAt))
		require.NotNil(t, got.PhotoObjectKey, "the photo is not touched by Update")
		assert.Equal(t, "k", *got.PhotoObjectKey)
	})

	t.Run("another user cannot update it", func(t *testing.T) {
		upd := fullDateMemorial(other, "Hijacked")
		upd.ID = created.ID
		_, err := repo.Update(ctx, upd, nilPlan)
		assert.ErrorIs(t, err, domain.ErrMemorialNotFound)

		got, err := repo.FindByIDAndUser(ctx, created.ID, owner)
		require.NoError(t, err)
		assert.Equal(t, "New name", got.FullName, "row unchanged")
	})
}

func TestMemorialRepository_Delete(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	owner := insertUser(t, db, "0900000001", "a@example.com")
	other := insertUser(t, db, "0900000002", "b@example.com")
	created, err := repo.Create(ctx, fullDateMemorial(owner, "A"), 100, nilPlan)
	require.NoError(t, err)

	_, err = repo.Delete(ctx, created.ID, other)
	assert.ErrorIs(t, err, domain.ErrMemorialNotFound, "not yours")
	_, err = repo.FindByIDAndUser(ctx, created.ID, owner)
	require.NoError(t, err, "still there after a refused delete")

	_, err = repo.Delete(ctx, created.ID, owner)
	require.NoError(t, err)
	_, err = repo.FindByIDAndUser(ctx, created.ID, owner)
	assert.ErrorIs(t, err, domain.ErrMemorialNotFound)

	_, err = repo.Delete(ctx, created.ID, owner)
	assert.ErrorIs(t, err, domain.ErrMemorialNotFound, "second delete")
}

func TestMemorialRepository_Create_LimitIsPerUser(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	a := insertUser(t, db, "0900000001", "a@example.com")
	b := insertUser(t, db, "0900000002", "b@example.com")

	for i := 0; i < 2; i++ {
		_, err := repo.Create(ctx, fullDateMemorial(a, fmt.Sprint("m", i)), 2, nilPlan)
		require.NoError(t, err)
	}
	_, err := repo.Create(ctx, fullDateMemorial(a, "third"), 2, nilPlan)
	assert.ErrorIs(t, err, domain.ErrMemorialLimitReached)

	_, err = repo.Create(ctx, fullDateMemorial(b, "other user is unaffected"), 2, nilPlan)
	require.NoError(t, err)

	got, err := repo.ListByUser(ctx, a)
	require.NoError(t, err)
	assert.Len(t, got, 2, "the refused create left nothing behind")
}

func TestMemorialRepository_Create_ConcurrentCannotExceedLimit(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	const max, attempts = 5, 20

	var wg sync.WaitGroup
	results := make(chan error, attempts)
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := repo.Create(ctx, fullDateMemorial(uid, fmt.Sprint("m", i)), max, nilPlan)
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)

	ok, refused := 0, 0
	for err := range results {
		switch err {
		case nil:
			ok++
		case domain.ErrMemorialLimitReached:
			refused++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	assert.Equal(t, max, ok)
	assert.Equal(t, attempts-max, refused)

	got, err := repo.ListByUser(ctx, uid)
	require.NoError(t, err)
	assert.Len(t, got, max, "never more than the cap, however the requests interleave")
}

// The database must refuse data the use case would have rejected, so a bug above
// it cannot store an impossible row. Each case names the constraint it must hit:
// a bare assert.Error would also pass on "column does not exist".
func TestMemorialRepository_DBConstraints(t *testing.T) {
	_, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	const base = `INSERT INTO memorials (user_id, full_name, relationship, death_calendar, death_date,
		death_day, death_month, death_leap_month, reminder_days_before, reminder_time,
		next_reminder_at, next_anniversary_date) VALUES ($1, 'x', %s)`
	tests := []struct {
		name       string
		values     string
		constraint string
	}{
		{"unknown relationship", `'UNCLE', 'solar', '2015-03-04', NULL, NULL, NULL, NULL, NULL, NULL, NULL`, "chk_memorials_relationship"},
		{"unknown calendar", `'FATHER', 'x', '2015-03-04', NULL, NULL, NULL, NULL, NULL, NULL, NULL`, "chk_memorials_death_calendar"},
		{"death_date before 1900", `'FATHER', 'solar', '1899-12-31', NULL, NULL, NULL, NULL, NULL, NULL, NULL`, "chk_memorials_death_date_min"},
		{"both forms at once", `'FATHER', 'lunar', '2015-03-04', 1, 1, false, NULL, NULL, NULL, NULL`, "chk_memorials_death_form"},
		{"neither form", `'FATHER', 'lunar', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL`, "chk_memorials_death_form"},
		{"partial form without leap flag", `'FATHER', 'lunar', NULL, 1, 1, NULL, NULL, NULL, NULL, NULL`, "chk_memorials_death_form"},
		{"leap month on solar", `'FATHER', 'solar', NULL, 1, 1, true, NULL, NULL, NULL, NULL`, "chk_memorials_leap_is_lunar"},
		{"lunar day 31", `'FATHER', 'lunar', NULL, 31, 1, false, NULL, NULL, NULL, NULL`, "chk_memorials_lunar_day"},
		{"month 13", `'FATHER', 'lunar', NULL, 1, 13, false, NULL, NULL, NULL, NULL`, "chk_memorials_death_month"},
		{"reminder days 31", `'FATHER', 'solar', '2015-03-04', NULL, NULL, NULL, 31, '07:00', NULL, NULL`, "chk_memorials_reminder_days"},
		{"reminder half set", `'FATHER', 'solar', '2015-03-04', NULL, NULL, NULL, 3, NULL, NULL, NULL`, "chk_memorials_reminder_all_or_none"},
		{"plan without a reminder", `'FATHER', 'solar', '2015-03-04', NULL, NULL, NULL, NULL, NULL, now(), current_date`, "chk_memorials_plan_needs_reminder"},
		{"plan missing the anniversary date", `'FATHER', 'solar', '2015-03-04', NULL, NULL, NULL, 3, '07:00', now(), NULL`, "chk_memorials_plan_pair"},
		{"plan missing the reminder instant", `'FATHER', 'solar', '2015-03-04', NULL, NULL, NULL, 3, '07:00', NULL, current_date`, "chk_memorials_plan_pair"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := db.Exec(ctx, fmt.Sprintf(base, tt.values), uid)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.constraint)
		})
	}
}

func TestMemorialRepository_DeletingUserDeletesMemorials(t *testing.T) {
	repo, db := newMemorialRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	_, err := repo.Create(ctx, fullDateMemorial(uid, "A"), 100, nilPlan)
	require.NoError(t, err)

	_, err = db.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	require.NoError(t, err)

	var n int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM memorials`).Scan(&n))
	assert.Zero(t, n, "ON DELETE CASCADE")
}
