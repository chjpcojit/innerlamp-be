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

func newNotificationStore(t *testing.T) (NotificationStore, database.Database) {
	t.Helper()
	db := connectTestDB(t)
	return NewNotificationRepository(db), db
}

func newNotificationWriter(t *testing.T, db database.Database) NotificationWriterStore {
	t.Helper()
	return NewNotificationWriter(db)
}

func newPushTokenRepo(t *testing.T) (domain.PushTokenRepository, database.Database) {
	t.Helper()
	db := connectTestDB(t)
	return NewPushTokenRepository(db), db
}

// insertSession creates a session row the token FK can point at.
func insertSession(t *testing.T, db database.Database, userID int64, sessionID string,
	expiresAt time.Time, revoked bool) {
	t.Helper()
	_, err := db.Exec(context.Background(), `INSERT INTO user_sessions
		(user_id, session_id, refresh_token_hash, expires_at, is_revoked)
		VALUES ($1, $2, $3, $4, $5)`,
		userID, sessionID, "hash-"+sessionID, expiresAt, revoked)
	require.NoError(t, err)
}

// insertNotificationAt writes a row with an explicit created_at, so paging
// tests do not depend on the wall clock.
func insertNotificationAt(t *testing.T, db database.Database, userID int64, key string, createdAt time.Time) int64 {
	t.Helper()
	var id int64
	err := db.QueryRow(context.Background(), `INSERT INTO notifications
		(user_id, type, title, body, idempotency_key, created_at)
		VALUES ($1, 'memorial_reminder', 'Giỗ', 'Ngày mai là giỗ.', $2, $3) RETURNING id`,
		userID, key, createdAt).Scan(&id)
	require.NoError(t, err)
	return id
}

func notification(key string) domain.NewNotification {
	return domain.NewNotification{
		UserID: 1, Type: domain.NotificationTypeMemorialReminder,
		Title: "Giỗ ông nội", Body: "Ngày mai là giỗ ông nội.",
		IdempotencyKey: key,
	}
}

func TestNotificationWriter_InsertTxCreatedOnce(t *testing.T) {
	db := connectTestDB(t)
	w := newNotificationWriter(t, db)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	n := notification("memorial:1:2026-11-23")
	n.UserID = uid

	tx, err := db.Begin(ctx)
	require.NoError(t, err)
	id1, created1, err := w.InsertTx(ctx, tx, n)
	require.NoError(t, err)
	assert.True(t, created1)
	assert.NotZero(t, id1)

	// The same key inside the same transaction is the same row.
	id2, created2, err := w.InsertTx(ctx, tx, n)
	require.NoError(t, err)
	assert.False(t, created2, "a retried key is not created again")
	assert.Equal(t, id1, id2)
	require.NoError(t, tx.Commit())

	var count int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1`, uid).Scan(&count))
	assert.Equal(t, 1, count)
}

func TestNotificationWriter_ConcurrentSameKeyCreatesOneRow(t *testing.T) {
	db := connectTestDB(t)
	w := newNotificationWriter(t, db)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	n := notification("memorial:1:2026-11-23")
	n.UserID = uid

	const workers = 2
	var wg sync.WaitGroup
	createdFlags := make([]bool, workers)
	errs := make([]error, workers)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			tx, err := db.Begin(ctx)
			if err != nil {
				errs[i] = err
				return
			}
			_, created, err := w.InsertTx(ctx, tx, n)
			if err == nil {
				err = tx.Commit()
			}
			createdFlags[i] = created
			errs[i] = err
		}(i)
	}
	close(start)
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}

	created := 0
	for _, c := range createdFlags {
		if c {
			created++
		}
	}
	assert.Equal(t, 1, created, "exactly one of two concurrent inserts created the row")

	var count int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1`, uid).Scan(&count))
	assert.Equal(t, 1, count)
}

func TestNotificationWriter_InsertTxRejectsInvalid(t *testing.T) {
	db := connectTestDB(t)
	w := newNotificationWriter(t, db)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	n := notification("")
	n.UserID = uid
	tx, err := db.Begin(ctx)
	require.NoError(t, err)
	_, _, err = w.InsertTx(ctx, tx, n)
	require.ErrorIs(t, err, domain.ErrInvalidNotification)
	require.NoError(t, tx.Rollback())

	var count int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1`, uid).Scan(&count))
	assert.Zero(t, count)
}

func TestNotificationWriter_DeleteByTargetTx(t *testing.T) {
	db := connectTestDB(t)
	w := newNotificationWriter(t, db)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	targetType := "memorial"
	for i, targetID := range []int64{7, 7, 8} {
		n := notification(fmt.Sprintf("memorial:%d:%d", targetID, i))
		n.UserID = uid
		n.TargetType = &targetType
		n.TargetID = &targetID
		tx, err := db.Begin(ctx)
		require.NoError(t, err)
		_, _, err = w.InsertTx(ctx, tx, n)
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
	}

	other := insertUser(t, db, "0900000002", "b@example.com")
	foreign := notification("memorial:7:other")
	foreign.UserID = other
	foreign.TargetType = &targetType
	seven := int64(7)
	foreign.TargetID = &seven
	txOther, err := db.Begin(ctx)
	require.NoError(t, err)
	_, _, err = w.InsertTx(ctx, txOther, foreign)
	require.NoError(t, err)
	require.NoError(t, txOther.Commit())

	tx, err := db.Begin(ctx)
	require.NoError(t, err)
	deleted, err := w.DeleteByTargetTx(ctx, tx, uid, targetType, 7)
	require.NoError(t, err)
	assert.Equal(t, int64(2), deleted)
	require.NoError(t, tx.Commit())

	var left int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1`, uid).Scan(&left))
	assert.Equal(t, 1, left, "the other target's row stays")
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1`, other).Scan(&left))
	assert.Equal(t, 1, left, "another user's rows for the same target_id stay")
}

func TestNotificationRepository_ListPageKeysetAndMonthBoundary(t *testing.T) {
	repo, db := newNotificationStore(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	decStart := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	janStart := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	same := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)

	first := insertNotificationAt(t, db, uid, "dec-1", same)
	second := insertNotificationAt(t, db, uid, "dec-2", same) // identical timestamp, higher id
	third := insertNotificationAt(t, db, uid, "dec-month-start", decStart)
	november := insertNotificationAt(t, db, uid, "nov", decStart.Add(-time.Microsecond))
	insertNotificationAt(t, db, uid, "nov-old", decStart.AddDate(0, 0, -15))

	// limit+1 rows are returned so the use case can tell there is more.
	items, hasOlder, err := repo.ListPage(ctx, uid, decStart, janStart, nil, 2)
	require.NoError(t, err)
	assert.True(t, hasOlder, "a row exists below the month start")
	require.Len(t, items, 3)
	assert.Equal(t, second, items[0].ID, "same timestamp: higher id first")
	assert.Equal(t, first, items[1].ID)
	assert.Equal(t, third, items[2].ID, "the row exactly at month start is included")

	// Keyset after the first row: the second same-timestamp row and the
	// month-start row follow, in order.
	after := &domain.NotificationCursor{Month: "2026-12", CreatedAt: &same, ID: second}
	items, _, err = repo.ListPage(ctx, uid, decStart, janStart, after, 10)
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.Equal(t, first, items[0].ID)
	assert.Equal(t, third, items[1].ID)

	// The row one microsecond before the month start belongs to November.
	items, hasOlder, err = repo.ListPage(ctx, uid, decStart.AddDate(0, -1, 0), decStart, nil, 10)
	require.NoError(t, err)
	assert.False(t, hasOlder)
	require.Len(t, items, 2)
	assert.Equal(t, november, items[0].ID)

	older, err := repo.NextOlderMonth(ctx, uid, decStart)
	require.NoError(t, err)
	require.NotNil(t, older)
	assert.True(t, older.Equal(decStart.Add(-time.Microsecond)))
}

func TestNotificationRepository_UnreadCountAndMarkRead(t *testing.T) {
	repo, db := newNotificationStore(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	other := insertUser(t, db, "0900000002", "b@example.com")

	id1 := insertNotificationAt(t, db, uid, "n1", time.Now().Add(-2*time.Hour))
	id2 := insertNotificationAt(t, db, uid, "n2", time.Now().Add(-time.Hour))

	count, err := repo.UnreadCount(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, 2, count)

	t0 := time.Now().Add(-time.Minute).UTC().Truncate(time.Microsecond)
	got, err := repo.MarkRead(ctx, uid, id1, t0)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.True(t, got.Equal(t0))

	// Reading again returns the stored value and does not move it.
	later := t0.Add(time.Hour)
	got, err = repo.MarkRead(ctx, uid, id1, later)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.True(t, got.Equal(t0), "read_at is set once")

	count, err = repo.UnreadCount(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	_, err = repo.MarkRead(ctx, other, id2, t0)
	assert.ErrorIs(t, err, domain.ErrNotificationNotFound, "a foreign row is a uniform 404")
	_, err = repo.MarkRead(ctx, uid, 999999, t0)
	assert.ErrorIs(t, err, domain.ErrNotificationNotFound)

	updated, err := repo.MarkAllRead(ctx, uid, later)
	require.NoError(t, err)
	assert.Equal(t, int64(1), updated)
	updated, err = repo.MarkAllRead(ctx, uid, later)
	require.NoError(t, err)
	assert.Zero(t, updated, "nothing unread is a valid, zero result")

	count, err = repo.UnreadCount(ctx, uid)
	require.NoError(t, err)
	assert.Zero(t, count)
}

func TestNotificationRepository_GetForDispatchAndSettings(t *testing.T) {
	repo, db := newNotificationStore(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	targetType := "memorial"
	targetID := int64(7)
	date := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	n := notification("memorial:7:2026-11-23")
	n.UserID = uid
	n.TargetType, n.TargetID, n.TargetDate = &targetType, &targetID, &date

	w := newNotificationWriter(t, db)
	tx, err := db.Begin(ctx)
	require.NoError(t, err)
	id, created, err := w.InsertTx(ctx, tx, n)
	require.NoError(t, err)
	assert.True(t, created)
	require.NoError(t, tx.Commit())

	due, err := repo.GetForDispatch(ctx, id)
	require.NoError(t, err)
	assert.True(t, due.PushEnabled)
	assert.Equal(t, domain.NotificationTypeMemorialReminder, due.Type)
	require.NotNil(t, due.Target)
	assert.Equal(t, domain.Target{Type: targetType, ID: targetID, Date: &date}, *due.Target)

	enabled, err := repo.GetSettings(ctx, uid)
	require.NoError(t, err)
	assert.True(t, enabled)
	enabled, err = repo.UpdateSettings(ctx, uid, false)
	require.NoError(t, err)
	assert.False(t, enabled)

	due, err = repo.GetForDispatch(ctx, id)
	require.NoError(t, err)
	assert.False(t, due.PushEnabled, "dispatch sees the account switch")

	_, err = repo.GetForDispatch(ctx, 999999)
	assert.ErrorIs(t, err, domain.ErrNotificationNotFound)
	_, err = repo.GetSettings(ctx, 999999)
	assert.ErrorIs(t, err, domain.ErrNotificationNotFound)
}

func TestPushTokenRepository_UpsertMovesAccountAndCaps(t *testing.T) {
	repo, db := newPushTokenRepo(t)
	ctx := context.Background()
	u1 := insertUser(t, db, "0900000001", "a@example.com")
	u2 := insertUser(t, db, "0900000002", "b@example.com")
	insertSession(t, db, u1, "s1", time.Now().Add(24*time.Hour), false)
	insertSession(t, db, u2, "s2", time.Now().Add(24*time.Hour), false)

	reg := func(uid int64, session, token string) *domain.PushToken {
		t.Helper()
		got, err := repo.UpsertWithCap(ctx, domain.PushTokenInput{
			UserID: uid, SessionID: session, Token: token, Platform: domain.PushPlatformIOS,
		}, 2)
		require.NoError(t, err)
		return got
	}

	reg(u1, "s1", "t1")
	reg(u1, "s1", "t2")
	reg(u1, "s1", "t3") // cap 2: t1 is the oldest and is evicted

	var n int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM user_push_tokens WHERE user_id = $1`, u1).Scan(&n))
	assert.Equal(t, 2, n, "cap is enforced per account")
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM user_push_tokens WHERE token = 't1'`).Scan(&n))
	assert.Zero(t, n)

	// The token still belongs to u1 whose session is active: another account
	// cannot steal it (AC28b, 409 at the HTTP layer).
	_, err := repo.UpsertWithCap(ctx, domain.PushTokenInput{
		UserID: u2, SessionID: "s2", Token: "t2", Platform: domain.PushPlatformIOS,
	}, 2)
	assert.ErrorIs(t, err, domain.ErrPushTokenConflict)
	require.NoError(t, db.QueryRow(ctx, `SELECT user_id FROM user_push_tokens WHERE token = 't2'`).Scan(&n))
	assert.Equal(t, u1, int64(n), "the owner did not change")

	// Once the old session is revoked, the address may move (a new install).
	_, err = db.Exec(ctx, `UPDATE user_sessions SET is_revoked = true WHERE session_id = 's1'`)
	require.NoError(t, err)
	moved := reg(u2, "s2", "t2")
	assert.Equal(t, u2, moved.UserID)
	assert.Equal(t, "s2", moved.SessionID)
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM user_push_tokens WHERE token = 't2'`).Scan(&n))
	assert.Equal(t, 1, n, "token is globally unique")
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM user_push_tokens WHERE user_id = $1`, u1).Scan(&n))
	assert.Equal(t, 1, n)

	// A deleted token is gone, and deleting again is false.
	deleted, err := repo.DeleteByToken(ctx, u2, "t2")
	require.NoError(t, err)
	assert.True(t, deleted)
	deleted, err = repo.DeleteByToken(ctx, u2, "t2")
	require.NoError(t, err)
	assert.False(t, deleted)
	deleted, err = repo.DeleteByToken(ctx, u2, "t3")
	require.NoError(t, err)
	assert.False(t, deleted, "a token of another account is not deleted")
	deleted, err = repo.DeleteByToken(ctx, u1, "t3")
	require.NoError(t, err)
	assert.True(t, deleted)
}

func TestPushTokenRepository_ActiveOnlyAndPrune(t *testing.T) {
	repo, db := newPushTokenRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")
	insertSession(t, db, uid, "s-active", time.Now().Add(24*time.Hour), false)
	insertSession(t, db, uid, "s-revoked", time.Now().Add(24*time.Hour), true)
	insertSession(t, db, uid, "s-expired", time.Now().Add(-time.Hour), false)

	for i, s := range []string{"s-active", "s-revoked", "s-expired"} {
		_, err := repo.UpsertWithCap(ctx, domain.PushTokenInput{
			UserID: uid, SessionID: s, Token: fmt.Sprintf("tok-%d", i), Platform: domain.PushPlatformAndroid,
		}, 10)
		require.NoError(t, err)
	}

	active, err := repo.ListActiveByUser(ctx, uid)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, "tok-0", active[0].Token)

	pruned, err := repo.PruneInactiveSessions(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(2), pruned)

	active, err = repo.ListActiveByUser(ctx, uid)
	require.NoError(t, err)
	require.Len(t, active, 1)

	var n int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM user_push_tokens WHERE user_id = $1`, uid).Scan(&n))
	assert.Equal(t, 1, n)
}

func TestPushTokenRepository_RejectsUnknownSession(t *testing.T) {
	repo, db := newPushTokenRepo(t)
	ctx := context.Background()
	uid := insertUser(t, db, "0900000001", "a@example.com")

	_, err := repo.UpsertWithCap(ctx, domain.PushTokenInput{
		UserID: uid, SessionID: "does-not-exist", Token: "tok", Platform: domain.PushPlatformIOS,
	}, 10)
	require.Error(t, err, "session_id is a real foreign key")

	var n int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM user_push_tokens WHERE user_id = $1`, uid).Scan(&n))
	assert.Zero(t, n)
}

func TestPushTokenRepository_ExpiredOldSessionAllowsMove(t *testing.T) {
	repo, db := newPushTokenRepo(t)
	ctx := context.Background()
	u1 := insertUser(t, db, "0900000001", "a@example.com")
	u2 := insertUser(t, db, "0900000002", "b@example.com")
	insertSession(t, db, u1, "s1", time.Now().Add(-time.Hour), false) // expired, not revoked
	insertSession(t, db, u2, "s2", time.Now().Add(24*time.Hour), false)

	_, err := repo.UpsertWithCap(ctx, domain.PushTokenInput{
		UserID: u1, SessionID: "s1", Token: "t1", Platform: domain.PushPlatformIOS,
	}, 5)
	require.NoError(t, err)

	moved, err := repo.UpsertWithCap(ctx, domain.PushTokenInput{
		UserID: u2, SessionID: "s2", Token: "t1", Platform: domain.PushPlatformIOS,
	}, 5)
	require.NoError(t, err, "expires_at is evaluated by the database, so an expired session may move")
	assert.Equal(t, u2, moved.UserID)
}
