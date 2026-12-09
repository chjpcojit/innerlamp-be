package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"chjpcoj.com.innerlamp/pkg/database"
)

func jobUser(t *testing.T, db database.Database, email, phone string) int64 {
	t.Helper()
	var id int64
	require.NoError(t, db.QueryRow(context.Background(), `INSERT INTO users
		(email, phone_number, password_hash, timezone) VALUES ($1, $2, 'x', 'Asia/Ho_Chi_Minh')
		RETURNING id`, email, phone).Scan(&id))
	return id
}

func jobMemorial(t *testing.T, db database.Database, uid int64, name string,
	anniversary, nextAt time.Time, lead int) int64 {
	t.Helper()
	var id int64
	require.NoError(t, db.QueryRow(context.Background(), `INSERT INTO memorials
		(user_id, full_name, relationship, death_calendar, death_date,
		 reminder_days_before, reminder_time, next_reminder_at, next_anniversary_date)
		VALUES ($1, $2, 'OTHER', 'solar', '2015-12-09', $3, '07:00', $4, $5) RETURNING id`,
		uid, name, lead, nextAt, anniversary).Scan(&id))
	return id
}

func notificationCount(t *testing.T, db database.Database, uid int64) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(context.Background(),
		`SELECT count(*) FROM notifications WHERE user_id = $1`, uid).Scan(&n))
	return n
}

// TestMemorialReminderJob_E2E runs the real job binary twice on a seeded
// Postgres: one inbox row per (entry, anniversary), a catch-up inside the
// anniversary day, and a skipped reminder that only rolls the plan.
func TestMemorialReminderJob_E2E(t *testing.T) {
	host, port, cleanup := startPostgres(t)
	t.Cleanup(cleanup)
	db := openDB(t, host, port)
	bin := seederBinaryPath(t, "memorialreminders")
	cfg := writeTempConfig(t, host, port, "0", nil)

	run := func() {
		t.Helper()
		res := runUntilExit(t, bin, cfg, 2*time.Minute)
		require.False(t, res.timedOut, "job timed out:\n%s", res.stderr)
		require.Equal(t, 0, res.exitCode, "job failed:\n%s", res.stderr)
	}

	vn, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	require.NoError(t, err)
	nowVN := time.Now().In(vn)
	today := time.Date(nowVN.Year(), nowVN.Month(), nowVN.Day(), 0, 0, 0, 0, time.UTC)
	yesterday := today.AddDate(0, 0, -1)

	uid := jobUser(t, db, "job-one@e2e.example.com", "0900000001")
	jobMemorial(t, db, uid, "Ông", today, time.Now().Add(-time.Hour), 0)

	// Two consecutive runs: the first creates one row, the second rolls the
	// plan forward and creates nothing (AC42, one per entry/anniversary).
	run()
	assert.Equal(t, 1, notificationCount(t, db, uid))
	run()
	assert.Equal(t, 1, notificationCount(t, db, uid), "the second run must not duplicate")

	// Catch-up: the moment passed yesterday, but the anniversary day is today,
	// so the next run still delivers (BR-MEM-13, AC41).
	catchUp := jobUser(t, db, "job-catchup@e2e.example.com", "0900000002")
	jobMemorial(t, db, catchUp, "Bà", today,
		time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 7, 0, 0, 0, vn), 1)
	run()
	assert.Equal(t, 1, notificationCount(t, db, catchUp), "a late reminder inside the anniversary day is sent")

	// Skipped: the anniversary day already ended, so no inbox row and the plan
	// rolls to the next anniversary (still due later, not now).
	skipped := jobUser(t, db, "job-skipped@e2e.example.com", "0900000003")
	skippedID := jobMemorial(t, db, skipped, "Chú", yesterday,
		time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 7, 0, 0, 0, vn), 1)
	run()
	assert.Zero(t, notificationCount(t, db, skipped), "an expired anniversary is not delivered")
	var nextAt time.Time
	require.NoError(t, db.QueryRow(context.Background(),
		`SELECT next_reminder_at FROM memorials WHERE id = $1`, skippedID).Scan(&nextAt))
	assert.True(t, nextAt.After(time.Now()), "the plan rolled to a future anniversary")
}

// TestMemorialReminderJob_E2E_PushEnabledWithoutProjectFailsFast — an enabled
// push config without a project must stop the run before any delivery.
func TestMemorialReminderJob_E2E_PushEnabledWithoutProjectFailsFast(t *testing.T) {
	host, port, cleanup := startPostgres(t)
	t.Cleanup(cleanup)
	bin := seederBinaryPath(t, "memorialreminders")
	cfg := writeTempConfig(t, host, port, "0", configOverrides{
		"notification": {"push": map[string]any{
			"enabled": true, "provider": "fcm", "project_id": "", "timeout": "5s",
		}},
	})

	res := runUntilExit(t, bin, cfg, time.Minute)
	require.False(t, res.timedOut, "job timed out:\n%s", res.stderr)
	assert.NotEqual(t, 0, res.exitCode, "push enabled without a project must fail startup")
	assert.Contains(t, res.stderr, "project_id", "the error names the missing key")
}
