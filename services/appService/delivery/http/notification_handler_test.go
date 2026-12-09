package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	jwtclaims "chjpcoj.com.innerlamp/pkg/jwt/claims"
	jwtcontext "chjpcoj.com.innerlamp/pkg/jwt/context"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

type fakeNotifUsecase struct {
	calls    int
	limit    *string
	cursor   string
	readAt   *time.Time
	settings *bool
	err      error
}

func (f *fakeNotifUsecase) List(_ context.Context, _ int64, limit *string, cursor string) (*domain.NotificationPage, error) {
	f.calls++
	f.limit, f.cursor = limit, cursor
	if f.err != nil {
		return nil, f.err
	}
	date := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	return &domain.NotificationPage{
		Items: []domain.Notification{{
			ID: 1, Type: domain.NotificationTypeMemorialReminder, Title: "Sổ giỗ", Body: "Còn 3 ngày.",
			Target:    &domain.Target{Type: "memorial", ID: 7, Date: &date},
			CreatedAt: time.Date(2026, 12, 9, 4, 0, 0, 0, time.UTC),
		}},
		Month: strp("2026-12"), HasMore: false,
	}, nil
}
func (f *fakeNotifUsecase) UnreadCount(context.Context, int64) (int, error) {
	f.calls++
	return 3, f.err
}
func (f *fakeNotifUsecase) MarkRead(context.Context, int64, int64) (*time.Time, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if f.readAt == nil {
		v := time.Date(2026, 12, 9, 4, 5, 0, 0, time.UTC)
		f.readAt = &v
	}
	return f.readAt, nil
}
func (f *fakeNotifUsecase) MarkAllRead(context.Context, int64) (int64, error) {
	f.calls++
	return 4, f.err
}
func (f *fakeNotifUsecase) GetSettings(context.Context, int64) (bool, error) {
	f.calls++
	return true, f.err
}
func (f *fakeNotifUsecase) UpdateSettings(_ context.Context, _ int64, enabled *bool) (bool, error) {
	f.calls++
	f.settings = enabled
	if f.err != nil {
		return false, f.err
	}
	if enabled == nil {
		return false, domain.InvalidPushSetting("push_enabled is required and must be a boolean")
	}
	return *enabled, nil
}
func (f *fakeNotifUsecase) RegisterToken(context.Context, int64, string, domain.PushTokenInput) (*domain.PushToken, error) {
	f.calls++
	return &domain.PushToken{ID: 1}, f.err
}
func (f *fakeNotifUsecase) DeleteToken(context.Context, int64, string) (bool, error) {
	f.calls++
	return true, f.err
}

func notifRequest(method, target, body, sid string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	extra := map[string]any{}
	if sid != "" {
		extra["sid"] = sid
	}
	claims := &jwtclaims.CustomClaims{UserID: "7", TokenType: jwtclaims.TokenTypeAccess,
		Extra: extra, RegisteredClaims: jwt.RegisteredClaims{}}
	return req.WithContext(jwtcontext.WithClaims(req.Context(), claims))
}

func notifMux(f *fakeNotifUsecase) *http.ServeMux {
	h := NewNotificationHandler(f)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/notifications", h.List)
	mux.HandleFunc("GET /v1/notifications/unread-count", h.UnreadCount)
	mux.HandleFunc("POST /v1/notifications/{id}/read", h.MarkRead)
	mux.HandleFunc("POST /v1/notifications/read-all", h.MarkAllRead)
	mux.HandleFunc("GET /v1/users/me/notification-settings", h.GetSettings)
	mux.HandleFunc("PATCH /v1/users/me/notification-settings", h.PatchSettings)
	mux.HandleFunc("PUT /v1/users/me/push-tokens", h.RegisterToken)
	mux.HandleFunc("DELETE /v1/users/me/push-tokens", h.DeleteToken)
	return mux
}

func TestNotificationHandler_ListShape(t *testing.T) {
	f := &fakeNotifUsecase{}
	rec := httptest.NewRecorder()
	notifMux(f).ServeHTTP(rec, notifRequest(http.MethodGet, "/v1/notifications?limit=2&cursor=abc", "", "s"))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	data := decode(t, rec)["data"].(map[string]any)
	assert.Equal(t, "2026-12", data["month"])
	assert.Equal(t, false, data["has_more"])
	assert.Nil(t, data["next_cursor"])
	items := data["items"].([]any)
	require.Len(t, items, 1)
	item := items[0].(map[string]any)
	assert.Equal(t, map[string]any{"type": "memorial", "id": float64(7)}, item["target"])
	assert.Equal(t, "2026-12-12", item["target_date"])
	assert.Equal(t, "2026-12-09T04:00:00Z", item["created_at"])
	assert.Contains(t, item, "read_at")
	assert.NotContains(t, item, "target_type")
	assert.NotContains(t, item, "target_id")
	require.NotNil(t, f.limit)
	assert.Equal(t, "2", *f.limit)
	assert.Equal(t, "abc", f.cursor)
}

func TestNotificationHandler_ListEmptyItemsIsArray(t *testing.T) {
	// An empty page: the fake always returns one row, so drive the empty branch
	// through a page with no items.
	h := NewNotificationHandler(&emptyNotifUsecase{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/notifications", h.List)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, notifRequest(http.MethodGet, "/v1/notifications", "", ""))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"items":[]`)
	assert.Contains(t, rec.Body.String(), `"month":null`)
}

type emptyNotifUsecase struct{ fakeNotifUsecase }

func (f *emptyNotifUsecase) List(context.Context, int64, *string, string) (*domain.NotificationPage, error) {
	return &domain.NotificationPage{Items: []domain.Notification{}}, nil
}

func TestNotificationHandler_LimitPresentButEmpty(t *testing.T) {
	f := &fakeNotifUsecase{}
	rec := httptest.NewRecorder()
	notifMux(f).ServeHTTP(rec, notifRequest(http.MethodGet, "/v1/notifications?limit=", "", "s"))
	require.NotNil(t, f.limit)
	assert.Equal(t, "", *f.limit, "present-empty must reach the use case, not look absent")
}

func TestNotificationHandler_InvalidLimitAndCursor(t *testing.T) {
	for name, err := range map[string]error{
		"limit":  domain.ErrInvalidLimit,
		"cursor": domain.ErrInvalidCursor,
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeNotifUsecase{err: err}
			rec := httptest.NewRecorder()
			notifMux(f).ServeHTTP(rec, notifRequest(http.MethodGet, "/v1/notifications", "", "s"))
			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Equal(t, "INVALID_"+strings.ToUpper(name), errCode(t, rec))
			assert.Equal(t, name, decode(t, rec)["details"].(map[string]any)["field"])
		})
	}
}

func TestNotificationHandler_MarkReadIDRules(t *testing.T) {
	for _, id := range []string{"x", "0", "-1", "1.5"} {
		t.Run(id, func(t *testing.T) {
			f := &fakeNotifUsecase{}
			rec := httptest.NewRecorder()
			notifMux(f).ServeHTTP(rec, notifRequest(http.MethodPost, "/v1/notifications/"+id+"/read", "", "s"))
			assert.Equal(t, http.StatusNotFound, rec.Code)
			assert.Equal(t, "NOTIFICATION_NOT_FOUND", errCode(t, rec))
			assert.Zero(t, f.calls)
		})
	}

	f := &fakeNotifUsecase{}
	rec := httptest.NewRecorder()
	notifMux(f).ServeHTTP(rec, notifRequest(http.MethodPost, "/v1/notifications/3/read", "", "s"))
	require.Equal(t, http.StatusOK, rec.Code)
	data := decode(t, rec)["data"].(map[string]any)
	assert.Equal(t, float64(3), data["id"])
	assert.Equal(t, "2026-12-09T04:05:00Z", data["read_at"])

	f.err = domain.ErrNotificationNotFound
	rec = httptest.NewRecorder()
	notifMux(f).ServeHTTP(rec, notifRequest(http.MethodPost, "/v1/notifications/9/read", "", "s"))
	assert.Equal(t, http.StatusNotFound, rec.Code, "foreign/missing is the same 404")
}

func TestNotificationHandler_SettingsAC24(t *testing.T) {
	for name, body := range map[string]string{
		"empty object": `{}`,
		"unknown key":  `{"enabled":true}`,
		"not boolean":  `{"push_enabled":"yes"}`,
		"malformed":    `nope`,
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeNotifUsecase{}
			rec := httptest.NewRecorder()
			notifMux(f).ServeHTTP(rec, notifRequest(http.MethodPatch, "/v1/users/me/notification-settings", body, "s"))
			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Equal(t, "VALIDATION_ERROR", errCode(t, rec))
			assert.Equal(t, "push_enabled", decode(t, rec)["details"].(map[string]any)["field"])
			assert.Zero(t, f.calls, "a malformed body must not reach the use case")
		})
	}

	f := &fakeNotifUsecase{}
	rec := httptest.NewRecorder()
	notifMux(f).ServeHTTP(rec, notifRequest(http.MethodPatch, "/v1/users/me/notification-settings", `{"push_enabled":false}`, "s"))
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, f.settings)
	assert.False(t, *f.settings)
}

func TestNotificationHandler_RegisterTokenNeedsSession(t *testing.T) {
	f := &fakeNotifUsecase{}
	// The handler passes the sid through; real auth always supplies it, and the
	// use case (mocked here) answers 401 when it is empty.
	h := NewNotificationHandler(&sidCheckingUsecase{})
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /v1/users/me/push-tokens", h.RegisterToken)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, notifRequest(http.MethodPut, "/v1/users/me/push-tokens", `{"token":"t","platform":"ios"}`, ""))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t, "UNAUTHORIZED", errCode(t, rec))
	_ = f
}

type sidCheckingUsecase struct{ fakeNotifUsecase }

func (f *sidCheckingUsecase) RegisterToken(_ context.Context, _ int64, sid string, _ domain.PushTokenInput) (*domain.PushToken, error) {
	if sid == "" {
		return nil, domain.ErrMissingSession
	}
	return &domain.PushToken{ID: 1}, nil
}

func TestNotificationHandler_DeleteTokenBlank(t *testing.T) {
	h := NewNotificationHandler(&blankTokenUsecase{})
	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /v1/users/me/push-tokens", h.DeleteToken)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, notifRequest(http.MethodDelete, "/v1/users/me/push-tokens", `{"token":"  "}`, "s"))
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, "token", decode(t, rec)["details"].(map[string]any)["field"])
}

type blankTokenUsecase struct{ fakeNotifUsecase }

func (f *blankTokenUsecase) DeleteToken(_ context.Context, _ int64, token string) (bool, error) {
	if strings.TrimSpace(token) == "" {
		return false, &domain.PushTokenValidationError{Field: "token", Message: "token is required"}
	}
	return true, nil
}

func TestNotificationHandler_UnreadAndReadAll(t *testing.T) {
	f := &fakeNotifUsecase{}
	rec := httptest.NewRecorder()
	notifMux(f).ServeHTTP(rec, notifRequest(http.MethodGet, "/v1/notifications/unread-count", "", "s"))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, float64(3), decode(t, rec)["data"].(map[string]any)["unread_count"])

	rec = httptest.NewRecorder()
	notifMux(f).ServeHTTP(rec, notifRequest(http.MethodPost, "/v1/notifications/read-all", "", "s"))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, float64(4), decode(t, rec)["data"].(map[string]any)["updated"])
}
