package usecase

import (
	"context"
	"time"

	"chjpcoj.com.innerlamp/pkg/push"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

// fakeNotificationRepository is a hand-written inbox fake: each method may be
// replaced by a func in a test; unset methods return harmless zero values.
type fakeNotificationRepository struct {
	userTimezone   func(ctx context.Context, userID int64) (string, error)
	newest         func(ctx context.Context, userID int64) (*time.Time, error)
	listPage       func(ctx context.Context, userID int64, start, end time.Time, after *domain.NotificationCursor, limit int) ([]domain.Notification, bool, error)
	olderMonth     func(ctx context.Context, userID int64, before time.Time) (*time.Time, error)
	unreadCount    func(ctx context.Context, userID int64) (int, error)
	markRead       func(ctx context.Context, userID, id int64, at time.Time) (*time.Time, error)
	markAllRead    func(ctx context.Context, userID int64, at time.Time) (int64, error)
	getForDispatch func(ctx context.Context, id int64) (*domain.DispatchNotification, error)
}

func (f *fakeNotificationRepository) UserTimezone(ctx context.Context, userID int64) (string, error) {
	if f.userTimezone == nil {
		return "Asia/Ho_Chi_Minh", nil
	}
	return f.userTimezone(ctx, userID)
}

func (f *fakeNotificationRepository) NewestCreatedAt(ctx context.Context, userID int64) (*time.Time, error) {
	if f.newest == nil {
		return nil, nil
	}
	return f.newest(ctx, userID)
}

func (f *fakeNotificationRepository) ListPage(ctx context.Context, userID int64, start, end time.Time,
	after *domain.NotificationCursor, limit int) ([]domain.Notification, bool, error) {
	if f.listPage == nil {
		return nil, false, nil
	}
	return f.listPage(ctx, userID, start, end, after, limit)
}

func (f *fakeNotificationRepository) NextOlderMonth(ctx context.Context, userID int64, before time.Time) (*time.Time, error) {
	if f.olderMonth == nil {
		return nil, nil
	}
	return f.olderMonth(ctx, userID, before)
}

func (f *fakeNotificationRepository) UnreadCount(ctx context.Context, userID int64) (int, error) {
	if f.unreadCount == nil {
		return 0, nil
	}
	return f.unreadCount(ctx, userID)
}

func (f *fakeNotificationRepository) MarkRead(ctx context.Context, userID, id int64, at time.Time) (*time.Time, error) {
	if f.markRead == nil {
		return &at, nil
	}
	return f.markRead(ctx, userID, id, at)
}

func (f *fakeNotificationRepository) MarkAllRead(ctx context.Context, userID int64, at time.Time) (int64, error) {
	if f.markAllRead == nil {
		return 0, nil
	}
	return f.markAllRead(ctx, userID, at)
}

func (f *fakeNotificationRepository) GetForDispatch(ctx context.Context, id int64) (*domain.DispatchNotification, error) {
	if f.getForDispatch == nil {
		return nil, domain.ErrNotificationNotFound
	}
	return f.getForDispatch(ctx, id)
}

type fakeSettingsRepository struct {
	get    func(ctx context.Context, userID int64) (bool, error)
	update func(ctx context.Context, userID int64, enabled bool) (bool, error)
}

func (f *fakeSettingsRepository) GetSettings(ctx context.Context, userID int64) (bool, error) {
	if f.get == nil {
		return true, nil
	}
	return f.get(ctx, userID)
}

func (f *fakeSettingsRepository) UpdateSettings(ctx context.Context, userID int64, enabled bool) (bool, error) {
	if f.update == nil {
		return enabled, nil
	}
	return f.update(ctx, userID, enabled)
}

type fakePushTokenRepository struct {
	upsert   func(ctx context.Context, in domain.PushTokenInput, max int) (*domain.PushToken, error)
	delete   func(ctx context.Context, userID int64, token string) (bool, error)
	deleteID func(ctx context.Context, userID, id int64) (bool, error)
	list     func(ctx context.Context, userID int64) ([]domain.PushToken, error)
	prune    func(ctx context.Context) (int64, error)
}

func (f *fakePushTokenRepository) UpsertWithCap(ctx context.Context, in domain.PushTokenInput, max int) (*domain.PushToken, error) {
	if f.upsert == nil {
		return &domain.PushToken{UserID: in.UserID, SessionID: in.SessionID, Token: in.Token, Platform: in.Platform}, nil
	}
	return f.upsert(ctx, in, max)
}

func (f *fakePushTokenRepository) DeleteByToken(ctx context.Context, userID int64, token string) (bool, error) {
	if f.delete == nil {
		return false, nil
	}
	return f.delete(ctx, userID, token)
}

func (f *fakePushTokenRepository) DeleteByTokenID(ctx context.Context, userID, id int64) (bool, error) {
	if f.deleteID == nil {
		return true, nil
	}
	return f.deleteID(ctx, userID, id)
}

func (f *fakePushTokenRepository) ListActiveByUser(ctx context.Context, userID int64) ([]domain.PushToken, error) {
	if f.list == nil {
		return nil, nil
	}
	return f.list(ctx, userID)
}

func (f *fakePushTokenRepository) PruneInactiveSessions(ctx context.Context) (int64, error) {
	if f.prune == nil {
		return 0, nil
	}
	return f.prune(ctx)
}

// fakeSender records every Message and returns the configured error.
type fakeSender struct {
	sent []push.Message
	// result is returned from Send; err, when set, is returned instead of a
	// per-token error; errByToken overrides both for the matching token.
	result     push.Result
	err        error
	errByToken map[string]error
}

func (f *fakeSender) Connect(context.Context) error { return nil }

func (f *fakeSender) Send(_ context.Context, m push.Message) (push.Result, error) {
	f.sent = append(f.sent, m)
	if err, ok := f.errByToken[m.Token]; ok {
		return f.result, err
	}
	return f.result, f.err
}

var (
	_ domain.NotificationRepository         = (*fakeNotificationRepository)(nil)
	_ domain.NotificationSettingsRepository = (*fakeSettingsRepository)(nil)
	_ domain.PushTokenRepository            = (*fakePushTokenRepository)(nil)
	_ push.Sender                           = (*fakeSender)(nil)
)
