package usecase

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"chjpcoj.com.innerlamp/pkg/push"
	"chjpcoj.com.innerlamp/services/appService/config"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

var notifNow = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

func notifConfig() config.NotificationConfig {
	return config.NotificationConfig{
		PageSize: 50, MaxPageSize: 100, MaxTokensPerUser: 2,
		Push: config.NotificationPushConfig{Enabled: true, Provider: "fcm", ProjectID: "p", Timeout: config.Duration(time.Second)},
	}
}

func newNotifFixture(t *testing.T) (*NotificationUsecase, *fakeNotificationRepository, *fakeSettingsRepository, *fakePushTokenRepository) {
	t.Helper()
	repo := &fakeNotificationRepository{}
	settings := &fakeSettingsRepository{}
	tokens := &fakePushTokenRepository{}
	uc := NewNotificationUsecase(repo, settings, tokens, notifConfig(), newLogger())
	uc.now = func() time.Time { return notifNow }
	return uc, repo, settings, tokens
}

func TestCursorRoundTrip(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	require.NoError(t, err)
	at := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	raw := encodeCursor(domain.NotificationCursor{Month: "2026-12", CreatedAt: &at, ID: 42})
	got, err := decodeCursor(raw, loc)
	require.NoError(t, err)
	assert.Equal(t, "2026-12", got.Month)
	require.NotNil(t, got.CreatedAt)
	assert.True(t, got.CreatedAt.Equal(at))
	assert.Equal(t, int64(42), got.ID)

	monthOnly := encodeCursor(domain.NotificationCursor{Month: "2026-11"})
	got, err = decodeCursor(monthOnly, loc)
	require.NoError(t, err)
	assert.Equal(t, "2026-11", got.Month)
	assert.Nil(t, got.CreatedAt)
}

func TestCursorRejectsMalformed(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	require.NoError(t, err)
	dec := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	rawWith := func(p cursorPayload) string {
		b, _ := json.Marshal(p)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	cases := map[string]string{
		"not base64":            "not-a-cursor!",
		"wrong version":         rawWith(cursorPayload{V: 2, Month: "2026-12"}),
		"bad month":             rawWith(cursorPayload{V: 1, Month: "2026-13"}),
		"month mismatches date": rawWith(cursorPayload{V: 1, Month: "2026-11", CreatedAt: &dec, ID: 3}),
		"id without date":       rawWith(cursorPayload{V: 1, Month: "2026-12", ID: 3}),
		"date without id":       rawWith(cursorPayload{V: 1, Month: "2026-12", CreatedAt: &dec}),
		"too long":              "a" + string(make([]byte, 600)),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := decodeCursor(raw, loc)
			assert.ErrorIs(t, err, domain.ErrInvalidCursor)
		})
	}
	_, err = decodeCursor("", loc)
	assert.ErrorIs(t, err, domain.ErrInvalidCursor)
}

func TestNotificationUsecase_ListLimit(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	require.NoError(t, err)
	newest := time.Date(2026, 12, 15, 9, 0, 0, 0, loc)

	for name, tc := range map[string]struct {
		raw  *string
		want int
	}{
		"absent":      {nil, 50},
		"capped":      {strp("500"), 100},
		"one":         {strp("1"), 1},
		"empty value": {strp(""), 0},
		"zero":        {strp("0"), 0},
		"negative":    {strp("-1"), 0},
		"nan":         {strp("abc"), 0},
	} {
		t.Run(name, func(t *testing.T) {
			uc, repo, _, _ := newNotifFixture(t)
			repo.newest = func(context.Context, int64) (*time.Time, error) { return &newest, nil }
			var seen int
			repo.listPage = func(_ context.Context, _ int64, _, _ time.Time, _ *domain.NotificationCursor, limit int) ([]domain.Notification, bool, error) {
				seen = limit
				return nil, false, nil
			}
			_, err := uc.List(context.Background(), 7, tc.raw, "")
			if tc.want == 0 {
				assert.ErrorIs(t, err, domain.ErrInvalidLimit)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, seen)
		})
	}
}

func TestNotificationUsecase_ListPageAssembly(t *testing.T) {
	uc, repo, _, _ := newNotifFixture(t)
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	require.NoError(t, err)
	newest := time.Date(2026, 12, 15, 9, 0, 0, 0, loc)
	repo.newest = func(context.Context, int64) (*time.Time, error) { return &newest, nil }

	items := []domain.Notification{
		{ID: 2, CreatedAt: time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)},
		{ID: 1, CreatedAt: time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)},
	}
	var gotStart, gotEnd time.Time
	repo.listPage = func(_ context.Context, _ int64, start, end time.Time, after *domain.NotificationCursor, limit int) ([]domain.Notification, bool, error) {
		gotStart, gotEnd = start, end
		assert.Nil(t, after)
		assert.Equal(t, 50, limit)
		return items, false, nil
	}

	page, err := uc.List(context.Background(), 7, nil, "")
	require.NoError(t, err)
	assert.Equal(t, "2026-12", *page.Month)
	assert.Len(t, page.Items, 2)
	assert.False(t, page.HasMore)
	assert.Nil(t, page.NextCursor)
	// The month is cut in the account zone: Dec 1 00:00 +07.
	assert.Equal(t, 0, gotStart.In(loc).Hour())
	assert.Equal(t, 1, gotStart.In(loc).Day())
	assert.Equal(t, time.January, gotEnd.In(loc).Month())
	// AC20: opening the list does not mark anything read.
	marked := false
	repo.markRead = func(context.Context, int64, int64, time.Time) (*time.Time, error) {
		marked = true
		return nil, nil
	}
	_, err = uc.List(context.Background(), 7, nil, "")
	require.NoError(t, err)
	assert.False(t, marked)
}

func TestNotificationUsecase_ListMoreInMonthAndOlder(t *testing.T) {
	uc, repo, _, _ := newNotifFixture(t)
	newest := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	repo.newest = func(context.Context, int64) (*time.Time, error) { return &newest, nil }

	items := []domain.Notification{
		{ID: 3, CreatedAt: time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)},
		{ID: 2, CreatedAt: time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)},
	}
	repo.listPage = func(_ context.Context, _ int64, _, _ time.Time, _ *domain.NotificationCursor, _ int) ([]domain.Notification, bool, error) {
		return items, true, nil
	}

	page, err := uc.List(context.Background(), 7, strp("1"), "")
	require.NoError(t, err)
	assert.Len(t, page.Items, 1)
	assert.True(t, page.HasMore)
	require.NotNil(t, page.NextCursor)
	cur, err := decodeCursor(*page.NextCursor, time.UTC)
	require.NoError(t, err)
	assert.Equal(t, int64(3), cur.ID)
	assert.Equal(t, "2026-12", cur.Month)

	// No more in this month, but an older month exists: the cursor starts it.
	older := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	repo.listPage = func(_ context.Context, _ int64, _, _ time.Time, _ *domain.NotificationCursor, _ int) ([]domain.Notification, bool, error) {
		return items[:1], true, nil
	}
	repo.olderMonth = func(context.Context, int64, time.Time) (*time.Time, error) { return &older, nil }
	page, err = uc.List(context.Background(), 7, nil, "")
	require.NoError(t, err)
	require.NotNil(t, page.NextCursor)
	cur, err = decodeCursor(*page.NextCursor, time.UTC)
	require.NoError(t, err)
	assert.Equal(t, "2026-11", cur.Month)
	assert.Nil(t, cur.CreatedAt, "an older-month cursor starts at its beginning")
}

func TestNotificationUsecase_ListSkipsEmptyMonth(t *testing.T) {
	uc, repo, _, _ := newNotifFixture(t)
	newest := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	repo.newest = func(context.Context, int64) (*time.Time, error) { return &newest, nil }
	older := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	repo.olderMonth = func(context.Context, int64, time.Time) (*time.Time, error) { return &older, nil }

	var starts []string
	repo.listPage = func(_ context.Context, _ int64, start, _ time.Time, _ *domain.NotificationCursor, _ int) ([]domain.Notification, bool, error) {
		starts = append(starts, start.Format("2006-01"))
		if len(starts) == 1 {
			return nil, true, nil // December's rows were all deleted
		}
		return []domain.Notification{{ID: 9, CreatedAt: older}}, false, nil
	}

	page, err := uc.List(context.Background(), 7, nil, "")
	require.NoError(t, err)
	assert.Equal(t, []string{"2026-12", "2026-11"}, starts)
	assert.Len(t, page.Items, 1)
	assert.Equal(t, "2026-11", *page.Month)
}

func TestNotificationUsecase_ListEmptyInbox(t *testing.T) {
	uc, _, _, _ := newNotifFixture(t)
	page, err := uc.List(context.Background(), 7, nil, "")
	require.NoError(t, err)
	assert.Nil(t, page.Month)
	assert.Empty(t, page.Items)
}

func TestNotificationUsecase_ReadState(t *testing.T) {
	uc, repo, _, _ := newNotifFixture(t)
	var gotAt time.Time
	repo.markRead = func(_ context.Context, userID, id int64, at time.Time) (*time.Time, error) {
		gotAt = at
		return &at, nil
	}
	readAt, err := uc.MarkRead(context.Background(), 7, 3)
	require.NoError(t, err)
	require.NotNil(t, readAt)
	assert.True(t, gotAt.Equal(notifNow))

	repo.markAllRead = func(_ context.Context, userID int64, at time.Time) (int64, error) { return 4, nil }
	n, err := uc.MarkAllRead(context.Background(), 7)
	require.NoError(t, err)
	assert.Equal(t, int64(4), n)

	repo.unreadCount = func(context.Context, int64) (int, error) { return 2, nil }
	n2, err := uc.UnreadCount(context.Background(), 7)
	require.NoError(t, err)
	assert.Equal(t, 2, n2)
}

func TestNotificationUsecase_Settings(t *testing.T) {
	uc, _, settings, _ := newNotifFixture(t)
	settings.get = func(context.Context, int64) (bool, error) { return true, nil }
	got, err := uc.GetSettings(context.Background(), 7)
	require.NoError(t, err)
	assert.True(t, got)

	// AC24: a missing switch is a 400 naming push_enabled.
	_, err = uc.UpdateSettings(context.Background(), 7, nil)
	var bad *domain.PushSettingError
	require.ErrorAs(t, err, &bad)
	assert.Equal(t, "push_enabled", bad.Field)
	assert.ErrorIs(t, err, domain.ErrInvalidPushSetting)

	enabled := false
	settings.update = func(_ context.Context, _ int64, v bool) (bool, error) { return v, nil }
	stored, err := uc.UpdateSettings(context.Background(), 7, &enabled)
	require.NoError(t, err)
	assert.False(t, stored)
}

func TestNotificationUsecase_RegisterToken(t *testing.T) {
	uc, _, _, tokens := newNotifFixture(t)

	_, err := uc.RegisterToken(context.Background(), 7, " ", domain.PushTokenInput{Token: "t", Platform: domain.PushPlatformIOS})
	assert.ErrorIs(t, err, domain.ErrMissingSession)

	var got domain.PushTokenInput
	var gotCap int
	tokens.upsert = func(_ context.Context, in domain.PushTokenInput, max int) (*domain.PushToken, error) {
		got, gotCap = in, max
		return &domain.PushToken{ID: 1, Token: in.Token}, nil
	}
	stored, err := uc.RegisterToken(context.Background(), 7, "sess-1",
		domain.PushTokenInput{Token: " tok ", Platform: domain.PushPlatformAndroid, DeviceName: strPtr("  ")})
	require.NoError(t, err)
	assert.Equal(t, "tok", stored.Token)
	assert.Equal(t, int64(7), got.UserID)
	assert.Equal(t, "sess-1", got.SessionID)
	assert.Nil(t, got.DeviceName)
	assert.Equal(t, 2, gotCap, "cap comes from notification.max_tokens_per_user")

	_, err = uc.RegisterToken(context.Background(), 7, "s", domain.PushTokenInput{Token: "t", Platform: "web"})
	assert.ErrorIs(t, err, domain.ErrInvalidPushToken)
}

func TestNotificationUsecase_DeleteToken(t *testing.T) {
	uc, _, _, tokens := newNotifFixture(t)
	_, err := uc.DeleteToken(context.Background(), 7, "   ")
	assert.ErrorIs(t, err, domain.ErrInvalidPushToken)

	var gotToken string
	tokens.delete = func(_ context.Context, _ int64, token string) (bool, error) {
		gotToken = token
		return true, nil
	}
	deleted, err := uc.DeleteToken(context.Background(), 7, "  tok  ")
	require.NoError(t, err)
	assert.True(t, deleted)
	assert.Equal(t, "tok", gotToken, "body value is trimmed")
}

// ---- Dispatch ----------------------------------------------------------

func dispatchFixture(t *testing.T) (*NotificationDispatcher, *fakeNotificationRepository, *fakePushTokenRepository, *fakeSender) {
	t.Helper()
	repo := &fakeNotificationRepository{}
	tokens := &fakePushTokenRepository{}
	sender := &fakeSender{}
	d := NewNotificationDispatcher(repo, tokens, sender, newLogger(), time.Second)
	return d, repo, tokens, sender
}

func dueNotification(enabled bool) *domain.DispatchNotification {
	targetType, targetID := "memorial", int64(7)
	date := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	return &domain.DispatchNotification{
		Notification: domain.Notification{
			ID: 11, UserID: 7, Type: domain.NotificationTypeMemorialReminder,
			Title: "Giỗ", Body: "Ngày mai là giỗ.",
			Target: &domain.Target{Type: targetType, ID: targetID, Date: &date},
		},
		PushEnabled: enabled,
	}
}

func TestDispatch_SkipsAccountSwitchAndNoTokens(t *testing.T) {
	d, repo, _, sender := dispatchFixture(t)
	repo.getForDispatch = func(context.Context, int64) (*domain.DispatchNotification, error) {
		return dueNotification(false), nil
	}
	require.NoError(t, d.Dispatch(context.Background(), 11))
	assert.Empty(t, sender.sent, "the account switch stops every send")

	repo.getForDispatch = func(context.Context, int64) (*domain.DispatchNotification, error) {
		return dueNotification(true), nil
	}
	require.NoError(t, d.Dispatch(context.Background(), 11))
	assert.Empty(t, sender.sent, "no active token sends nothing")
}

func TestDispatch_SendsPerTokenWithData(t *testing.T) {
	d, repo, tokens, sender := dispatchFixture(t)
	repo.getForDispatch = func(context.Context, int64) (*domain.DispatchNotification, error) {
		return dueNotification(true), nil
	}
	tokens.list = func(context.Context, int64) ([]domain.PushToken, error) {
		return []domain.PushToken{{ID: 1, Token: "t1"}, {ID: 2, Token: "t2"}}, nil
	}
	require.NoError(t, d.Dispatch(context.Background(), 11))
	require.Len(t, sender.sent, 2)
	assert.Equal(t, "11", sender.sent[0].Data["notification_id"])
	assert.Equal(t, "memorial", sender.sent[0].Data["target_type"])
	assert.Equal(t, "7", sender.sent[0].Data["target_id"])
	assert.Equal(t, "2026-11-23", sender.sent[0].Data["target_date"])

	// target=null omits every target_* key (Q-A2).
	noTarget := dueNotification(true)
	noTarget.Target = nil
	repo.getForDispatch = func(context.Context, int64) (*domain.DispatchNotification, error) { return noTarget, nil }
	sender.sent = nil
	require.NoError(t, d.Dispatch(context.Background(), 11))
	require.Len(t, sender.sent, 2)
	_, hasType := sender.sent[0].Data["target_type"]
	assert.False(t, hasType)
}

func TestDispatch_InvalidTokenPrunedTransientKept(t *testing.T) {
	d, repo, tokens, sender := dispatchFixture(t)
	repo.getForDispatch = func(context.Context, int64) (*domain.DispatchNotification, error) {
		return dueNotification(true), nil
	}
	tokens.list = func(context.Context, int64) ([]domain.PushToken, error) {
		return []domain.PushToken{{ID: 1, Token: "gone"}, {ID: 2, Token: "flaky"}}, nil
	}
	sender.errByToken = map[string]error{
		"gone":  push.ErrInvalidToken,
		"flaky": push.ErrTransient,
	}
	var deleted []int64
	tokens.deleteID = func(_ context.Context, userID, id int64) (bool, error) {
		deleted = append(deleted, id)
		return true, nil
	}

	require.NoError(t, d.Dispatch(context.Background(), 11))
	assert.Equal(t, []int64{1}, deleted, "only the invalid token is deleted")
	assert.Len(t, sender.sent, 2)
}

func TestDispatch_LoadFailureIsReturned(t *testing.T) {
	d, repo, _, _ := dispatchFixture(t)
	repo.getForDispatch = func(context.Context, int64) (*domain.DispatchNotification, error) {
		return nil, errors.New("db down")
	}
	require.Error(t, d.Dispatch(context.Background(), 11))
}
