package e2e

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"chjpcoj.com.innerlamp/pkg/database"
)

type notificationData struct {
	ID     int64  `json:"id"`
	Type   string `json:"type"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Target *struct {
		Type string `json:"type"`
		ID   int64  `json:"id"`
	} `json:"target"`
	TargetDate *string    `json:"target_date"`
	ReadAt     *time.Time `json:"read_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

type notificationPageData struct {
	Items      []notificationData `json:"items"`
	Month      *string            `json:"month"`
	HasMore    bool               `json:"has_more"`
	NextCursor *string            `json:"next_cursor"`
}

func e2eUserID(t *testing.T, db database.Database, phone string) int64 {
	t.Helper()
	var id int64
	require.NoError(t, db.QueryRow(context.Background(),
		`SELECT id FROM users WHERE email = $1`, e2eEmail(phone)).Scan(&id))
	return id
}

func insertInboxRow(t *testing.T, db database.Database, userID int64, key, title string,
	createdAt time.Time, targetType *string, targetID *int64, targetDate *time.Time) int64 {
	t.Helper()
	var id int64
	require.NoError(t, db.QueryRow(context.Background(), `INSERT INTO notifications
		(user_id, type, title, body, target_type, target_id, target_date, idempotency_key, created_at)
		VALUES ($1, 'memorial_reminder', $2, 'Nội dung thông báo.', $3, $4, $5, $6, $7) RETURNING id`,
		userID, title, targetType, targetID, targetDate, key, createdAt).Scan(&id))
	return id
}

// TestNotificationFlow_E2E drives docs/specs/features/notification against the
// real binary and a fresh Postgres, with push disabled (no Firebase project).
func TestNotificationFlow_E2E(t *testing.T) {
	baseURL, client, db := newE2EServerWithDB(t)
	api := &apiClient{t: t, baseURL: baseURL, http: client}

	routes := []struct{ method, path, body string }{
		{http.MethodGet, "/v1/notifications", ""},
		{http.MethodGet, "/v1/notifications/unread-count", ""},
		{http.MethodPost, "/v1/notifications/1/read", ""},
		{http.MethodPost, "/v1/notifications/read-all", ""},
		{http.MethodGet, "/v1/users/me/notification-settings", ""},
		{http.MethodPatch, "/v1/users/me/notification-settings", `{"push_enabled":false}`},
		{http.MethodPut, "/v1/users/me/push-tokens", `{"token":"t","platform":"ios"}`},
		{http.MethodDelete, "/v1/users/me/push-tokens", `{"token":"t"}`},
	}

	t.Run("all eight routes require auth and carry no-store", func(t *testing.T) {
		api.t = t
		for _, rt := range routes {
			res := api.do(rt.method, rt.path, nil, "")
			assert.Equal(t, http.StatusUnauthorized, res.status, "%s %s: %s", rt.method, rt.path, res.raw)
			assert.Equal(t, "no-store", res.header.Get("Cache-Control"), rt.path)
			assert.Equal(t, "UNAUTHORIZED", res.errorCode())
		}
	})

	t.Run("empty inbox, paging, limits and cursor", func(t *testing.T) {
		api.t = t
		phone := api.registerUser()
		tok := api.login(phone, deviceA).AccessToken
		uid := e2eUserID(t, db, phone)

		res := api.do(http.MethodGet, "/v1/notifications", nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		assert.Contains(t, res.raw, `"items":[]`, "items is [] never null")
		var empty notificationPageData
		res.data(&empty)
		assert.Nil(t, empty.Month)
		assert.False(t, empty.HasMore)
		assert.Nil(t, empty.NextCursor)

		targetType := "memorial"
		targetID := int64(7)
		date := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
		older := insertInboxRow(t, db, uid, "nov", "Tháng 11",
			time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC), &targetType, &targetID, nil)
		first := insertInboxRow(t, db, uid, "dec-1", "Giỗ ông",
			time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC), &targetType, &targetID, &date)
		second := insertInboxRow(t, db, uid, "dec-2", "Giỗ bà",
			time.Date(2026, 12, 9, 4, 0, 0, 0, time.UTC), nil, nil, nil)
		third := insertInboxRow(t, db, uid, "dec-0", "Đầu tháng",
			time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC), nil, nil, nil)

		res = api.do(http.MethodGet, "/v1/notifications?limit=2", nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var page notificationPageData
		res.data(&page)
		require.Len(t, page.Items, 2)
		assert.Equal(t, "2026-12", *page.Month)
		assert.True(t, page.HasMore)
		require.NotNil(t, page.NextCursor)

		// Contract shape.
		newest := page.Items[0]
		assert.Equal(t, second, newest.ID)
		assert.Equal(t, "memorial_reminder", newest.Type)
		assert.Nil(t, newest.Target, "target is null when the row has none")
		assert.Nil(t, newest.TargetDate)
		assert.Nil(t, newest.ReadAt)
		assert.Equal(t, time.UTC, newest.CreatedAt.Location())
		withTarget := page.Items[1]
		assert.Equal(t, first, withTarget.ID)
		require.NotNil(t, withTarget.Target)
		assert.Equal(t, "memorial", withTarget.Target.Type)
		assert.Equal(t, int64(7), withTarget.Target.ID)
		require.NotNil(t, withTarget.TargetDate)
		assert.Equal(t, "2026-12-12", *withTarget.TargetDate)
		assert.NotContains(t, res.raw, "target_type")
		assert.NotContains(t, res.raw, "idempotency_key")
		assert.NotContains(t, res.raw, "user_id")

		// Follow the cursor within the month: the third December row.
		res = api.do(http.MethodGet, "/v1/notifications?limit=2&cursor="+url.QueryEscape(*page.NextCursor), nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		res.data(&page)
		require.Len(t, page.Items, 1)
		assert.Equal(t, third, page.Items[0].ID)
		assert.True(t, page.HasMore, "November is older")
		require.NotNil(t, page.NextCursor)

		// Month rollover: a first page that exhausts December points at November.
		res = api.do(http.MethodGet, "/v1/notifications?limit=10", nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		res.data(&page)
		require.Len(t, page.Items, 3)
		assert.True(t, page.HasMore)
		require.NotNil(t, page.NextCursor)

		res = api.do(http.MethodGet, "/v1/notifications?limit=10&cursor="+url.QueryEscape(*page.NextCursor), nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		res.data(&page)
		require.Len(t, page.Items, 1)
		assert.Equal(t, older, page.Items[0].ID)
		assert.Equal(t, "2026-11", *page.Month)

		// limit= is present-but-empty: 400, not the default.
		res = api.do(http.MethodGet, "/v1/notifications?limit=", nil, tok)
		assert.Equal(t, http.StatusBadRequest, res.status)
		assert.Equal(t, "INVALID_LIMIT", res.errorCode())
		assert.Equal(t, "limit", res.details()["field"])

		res = api.do(http.MethodGet, "/v1/notifications?limit=0", nil, tok)
		assert.Equal(t, http.StatusBadRequest, res.status)
		assert.Equal(t, "INVALID_LIMIT", res.errorCode())

		res = api.do(http.MethodGet, "/v1/notifications?cursor=not-a-cursor", nil, tok)
		assert.Equal(t, http.StatusBadRequest, res.status)
		assert.Equal(t, "INVALID_CURSOR", res.errorCode())
		assert.Equal(t, "cursor", res.details()["field"])

		// Opening the list marks nothing read.
		res = api.do(http.MethodGet, "/v1/notifications/unread-count", nil, tok)
		var count struct {
			UnreadCount int `json:"unread_count"`
		}
		res.data(&count)
		assert.Equal(t, 4, count.UnreadCount)
	})

	t.Run("mark one read is idempotent and foreign ids are 404", func(t *testing.T) {
		api.t = t
		phone := api.registerUser()
		tok := api.login(phone, deviceA).AccessToken
		uid := e2eUserID(t, db, phone)
		id := insertInboxRow(t, db, uid, "one", "Giỗ", time.Now().Add(-time.Hour).UTC(), nil, nil, nil)

		res := api.do(http.MethodPost, fmt.Sprintf("/v1/notifications/%d/read", id), nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var read struct {
			ID     int64     `json:"id"`
			ReadAt time.Time `json:"read_at"`
		}
		res.data(&read)
		assert.Equal(t, id, read.ID)
		assert.Equal(t, time.UTC, read.ReadAt.Location())
		firstRead := read.ReadAt

		res = api.do(http.MethodPost, fmt.Sprintf("/v1/notifications/%d/read", id), nil, tok)
		require.Equal(t, http.StatusOK, res.status)
		res.data(&read)
		assert.True(t, read.ReadAt.Equal(firstRead), "already read returns the stored value")

		res = api.do(http.MethodPost, "/v1/notifications/not-a-number/read", nil, tok)
		assert.Equal(t, http.StatusNotFound, res.status)
		assert.Equal(t, "NOTIFICATION_NOT_FOUND", res.errorCode())

		otherPhone := api.registerUser()
		otherTok := api.login(otherPhone, deviceA).AccessToken
		res = api.do(http.MethodPost, fmt.Sprintf("/v1/notifications/%d/read", id), nil, otherTok)
		assert.Equal(t, http.StatusNotFound, res.status, "a foreign row is the same 404")
	})

	t.Run("read-all covers months not loaded", func(t *testing.T) {
		api.t = t
		phone := api.registerUser()
		tok := api.login(phone, deviceA).AccessToken
		uid := e2eUserID(t, db, phone)
		insertInboxRow(t, db, uid, "dec", "Tháng 12", time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC), nil, nil, nil)
		insertInboxRow(t, db, uid, "nov", "Tháng 11", time.Date(2026, 11, 5, 3, 0, 0, 0, time.UTC), nil, nil, nil)

		// The client reads only the newest page; read-all still covers November.
		res := api.do(http.MethodGet, "/v1/notifications?limit=1", nil, tok)
		require.Equal(t, http.StatusOK, res.status)

		res = api.do(http.MethodPost, "/v1/notifications/read-all", nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var all struct {
			Updated int64 `json:"updated"`
		}
		res.data(&all)
		assert.Equal(t, int64(2), all.Updated)

		res = api.do(http.MethodPost, "/v1/notifications/read-all", nil, tok)
		res.data(&all)
		assert.Zero(t, all.Updated)
	})

	t.Run("settings switch and AC24 errors", func(t *testing.T) {
		api.t = t
		tok := api.login(api.registerUser(), deviceA).AccessToken

		res := api.do(http.MethodGet, "/v1/users/me/notification-settings", nil, tok)
		require.Equal(t, http.StatusOK, res.status)
		var settings struct {
			PushEnabled bool `json:"push_enabled"`
		}
		res.data(&settings)
		assert.True(t, settings.PushEnabled, "default is true")

		for name, body := range map[string]string{
			"empty": `{}`, "unknown": `{"enabled":true}`, "not bool": `{"push_enabled":"x"}`,
		} {
			res = api.do(http.MethodPatch, "/v1/users/me/notification-settings", settingsBody(body), tok)
			assert.Equal(t, http.StatusBadRequest, res.status, name)
			assert.Equal(t, "VALIDATION_ERROR", res.errorCode(), name)
			assert.Equal(t, "push_enabled", res.details()["field"], name)
		}

		res = api.do(http.MethodPatch, "/v1/users/me/notification-settings", map[string]any{"push_enabled": false}, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		res.data(&settings)
		assert.False(t, settings.PushEnabled)

		res = api.do(http.MethodGet, "/v1/users/me/notification-settings", nil, tok)
		res.data(&settings)
		assert.False(t, settings.PushEnabled)
	})

	t.Run("a token owned by another active account is a 409", func(t *testing.T) {
		api.t = t
		phoneA := api.registerUser()
		tokA := api.login(phoneA, deviceA).AccessToken
		uidA := e2eUserID(t, db, phoneA)
		body := map[string]any{"token": "fcm-owned", "platform": "ios"}

		res := api.do(http.MethodPut, "/v1/users/me/push-tokens", body, tokA)
		require.Equal(t, http.StatusOK, res.status, res.raw)

		phoneB := api.registerUser()
		tokB := api.login(phoneB, deviceA).AccessToken
		uidB := e2eUserID(t, db, phoneB)
		res = api.do(http.MethodPut, "/v1/users/me/push-tokens", body, tokB)
		assert.Equal(t, http.StatusConflict, res.status, res.raw)
		assert.Equal(t, "PUSH_TOKEN_CONFLICT", res.errorCode())

		var owner int64
		require.NoError(t, db.QueryRow(context.Background(),
			`SELECT user_id FROM user_push_tokens WHERE token = 'fcm-owned'`).Scan(&owner))
		assert.Equal(t, uidA, owner, "the owner did not change")

		// Once A signs out, B may register the address (a new install).
		_, err := db.Exec(context.Background(),
			`UPDATE user_sessions SET is_revoked = true WHERE user_id = $1`, uidA)
		require.NoError(t, err)
		res = api.do(http.MethodPut, "/v1/users/me/push-tokens", body, tokB)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		require.NoError(t, db.QueryRow(context.Background(),
			`SELECT user_id FROM user_push_tokens WHERE token = 'fcm-owned'`).Scan(&owner))
		assert.Equal(t, uidB, owner)
	})

	t.Run("push token lifecycle and logout deactivates it", func(t *testing.T) {
		api.t = t
		phone := api.registerUser()
		tok := api.login(phone, deviceA).AccessToken
		uid := e2eUserID(t, db, phone)

		body := map[string]any{"token": "fcm-e2e-token", "platform": "ios", "device_name": "iPhone"}
		res := api.do(http.MethodPut, "/v1/users/me/push-tokens", body, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var reg struct {
			Registered bool `json:"registered"`
		}
		res.data(&reg)
		assert.True(t, reg.Registered)

		// Registering again keeps one row.
		res = api.do(http.MethodPut, "/v1/users/me/push-tokens", body, tok)
		require.Equal(t, http.StatusOK, res.status)
		var rows int
		require.NoError(t, db.QueryRow(context.Background(),
			`SELECT count(*) FROM user_push_tokens WHERE user_id = $1`, uid).Scan(&rows))
		assert.Equal(t, 1, rows)

		// The token is active while the session is.
		var active int
		require.NoError(t, db.QueryRow(context.Background(), `SELECT count(*) FROM user_push_tokens t
			JOIN user_sessions s ON s.session_id = t.session_id AND s.user_id = t.user_id
			WHERE t.user_id = $1 AND s.is_revoked = false AND s.expires_at > now()`, uid).Scan(&active))
		assert.Equal(t, 1, active)

		// Logging out revokes the session; the token row stays but is inactive.
		res = api.do(http.MethodPost, "/v1/auth/logout", nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		require.NoError(t, db.QueryRow(context.Background(), `SELECT count(*) FROM user_push_tokens t
			JOIN user_sessions s ON s.session_id = t.session_id AND s.user_id = t.user_id
			WHERE t.user_id = $1 AND s.is_revoked = false AND s.expires_at > now()`, uid).Scan(&active))
		assert.Zero(t, active, "a revoked session stops push")

		// Delete needs a fresh token (the session above is gone).
		tok2 := api.login(phone, deviceA).AccessToken
		res = api.do(http.MethodDelete, "/v1/users/me/push-tokens", map[string]any{"token": "fcm-e2e-token"}, tok2)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var del struct {
			Deleted bool `json:"deleted"`
		}
		res.data(&del)
		assert.True(t, del.Deleted)
		res = api.do(http.MethodDelete, "/v1/users/me/push-tokens", map[string]any{"token": "fcm-e2e-token"}, tok2)
		res.data(&del)
		assert.False(t, del.Deleted, "deleting again is false, still 200")

		res = api.do(http.MethodDelete, "/v1/users/me/push-tokens", map[string]any{"token": "  "}, tok2)
		assert.Equal(t, http.StatusBadRequest, res.status)
		assert.Equal(t, "token", res.details()["field"])
	})
}

// settingsBody turns a literal settings JSON object into a map the client can
// marshal; the E2E uses literals so a malformed body stays malformed.
func settingsBody(raw string) any {
	switch raw {
	case "{}":
		return map[string]any{}
	case `{"enabled":true}`:
		return map[string]any{"enabled": true}
	case `{"push_enabled":"x"}`:
		return map[string]any{"push_enabled": "x"}
	default:
		return raw
	}
}

// TestNotificationService_E2E_PushEnabledWithoutProjectRefusesToStart — the
// service (not just the job) must fail startup when push is enabled but the
// project is missing; a silently disabled sender would drop every push.
func TestNotificationService_E2E_PushEnabledWithoutProjectRefusesToStart(t *testing.T) {
	host, port, cleanup := startPostgres(t)
	t.Cleanup(cleanup)
	bin := binaryPath(t)
	cfg := writeTempConfig(t, host, port, "0", configOverrides{
		"notification": {"push": map[string]any{
			"enabled": true, "provider": "fcm", "project_id": "", "timeout": "5s",
		}},
	})

	res := runUntilExit(t, bin, cfg, 30*time.Second)
	require.False(t, res.timedOut, "the service started instead of failing fast:\n%s", res.stderr)
	assert.NotEqual(t, 0, res.exitCode)
	assert.Contains(t, res.stderr, "project_id")
}
