package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	jwtclaims "chjpcoj.com.innerlamp/pkg/jwt/claims"
	jwtcontext "chjpcoj.com.innerlamp/pkg/jwt/context"
	deliveryhttp "chjpcoj.com.innerlamp/services/appService/delivery/http"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

type fakeNotificationUsecase struct{ calls int }

func (f *fakeNotificationUsecase) call() { f.calls++ }

func (f *fakeNotificationUsecase) List(context.Context, int64, *string, string) (*domain.NotificationPage, error) {
	f.call()
	return &domain.NotificationPage{Items: []domain.Notification{}}, nil
}
func (f *fakeNotificationUsecase) UnreadCount(context.Context, int64) (int, error) {
	f.call()
	return 0, nil
}
func (f *fakeNotificationUsecase) MarkRead(context.Context, int64, int64) (*time.Time, error) {
	f.call()
	now := time.Now()
	return &now, nil
}
func (f *fakeNotificationUsecase) MarkAllRead(context.Context, int64) (int64, error) {
	f.call()
	return 0, nil
}
func (f *fakeNotificationUsecase) GetSettings(context.Context, int64) (bool, error) {
	f.call()
	return true, nil
}
func (f *fakeNotificationUsecase) UpdateSettings(context.Context, int64, *bool) (bool, error) {
	f.call()
	return false, nil
}
func (f *fakeNotificationUsecase) RegisterToken(_ context.Context, userID int64, sessionID string, _ domain.PushTokenInput) (*domain.PushToken, error) {
	f.call()
	if sessionID == "" {
		return nil, domain.ErrMissingSession
	}
	return &domain.PushToken{ID: 1}, nil
}
func (f *fakeNotificationUsecase) DeleteToken(context.Context, int64, string) (bool, error) {
	f.call()
	return true, nil
}

// notificationAuth carries a session id, like a real access token.
func notificationAuth(withSession bool) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				deliveryhttp.WriteAuthError(w, r, nil)
				return
			}
			extra := map[string]any{}
			if withSession {
				extra["sid"] = "sess-1"
			}
			claims := &jwtclaims.CustomClaims{UserID: "7", TokenType: jwtclaims.TokenTypeAccess,
				Extra: extra, RegisteredClaims: jwt.RegisteredClaims{}}
			next(w, r.WithContext(jwtcontext.WithClaims(r.Context(), claims)))
		}
	}
}

type notifRoute struct{ method, path, body string }

var notificationRoutes = []notifRoute{
	{http.MethodGet, "/v1/notifications", ""},
	{http.MethodGet, "/v1/notifications/unread-count", ""},
	{http.MethodPost, "/v1/notifications/3/read", ""},
	{http.MethodPost, "/v1/notifications/read-all", ""},
	{http.MethodGet, "/v1/users/me/notification-settings", ""},
	{http.MethodPatch, "/v1/users/me/notification-settings", `{"push_enabled":false}`},
	{http.MethodPut, "/v1/users/me/push-tokens", `{"token":"t","platform":"ios"}`},
	{http.MethodDelete, "/v1/users/me/push-tokens", `{"token":"t"}`},
}

func newNotificationRouteMux(t *testing.T, max int64, withSession bool) (*http.ServeMux, *fakeNotificationUsecase) {
	t.Helper()
	read, err := deliveryhttp.NewUserRateLimit(max, time.Hour)
	if err != nil {
		t.Fatalf("NewUserRateLimit: %v", err)
	}
	write, err := deliveryhttp.NewUserRateLimit(max, time.Hour)
	if err != nil {
		t.Fatalf("NewUserRateLimit write: %v", err)
	}
	token, err := deliveryhttp.NewUserRateLimit(max, time.Hour)
	if err != nil {
		t.Fatalf("NewUserRateLimit token: %v", err)
	}
	uc := &fakeNotificationUsecase{}
	mux := http.NewServeMux()
	registerNotificationRoutes(mux, notificationAuth(withSession), deliveryhttp.NoStore{},
		read, write, token, deliveryhttp.NewNotificationHandler(uc))
	return mux, uc
}

func doNotification(mux *http.ServeMux, rt notifRoute, authed bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(rt.method, rt.path, strings.NewReader(rt.body))
	req.Header.Set("Content-Type", "application/json")
	if authed {
		req.Header.Set("Authorization", "Bearer x")
	}
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	return rr
}

func TestRegisterNotificationRoutes_EveryRouteRequiresAuth(t *testing.T) {
	for _, rt := range notificationRoutes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			mux, uc := newNotificationRouteMux(t, 100, true)
			rr := doNotification(mux, rt, false)
			if rr.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401; body %s", rr.Code, rr.Body.String())
			}
			if got := rr.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control on 401 = %q, want no-store", got)
			}
			if uc.calls != 0 {
				t.Errorf("use case ran %d times for an unauthenticated request", uc.calls)
			}
		})
	}
}

func TestRegisterNotificationRoutes_AllRoutesMountedAndNoStore(t *testing.T) {
	for _, rt := range notificationRoutes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			mux, _ := newNotificationRouteMux(t, 100, true)
			rr := doNotification(mux, rt, true)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body %s", rr.Code, rr.Body.String())
			}
			if got := rr.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", got)
			}
		})
	}
}

func TestRegisterNotificationRoutes_TokenRouteNeedsSession(t *testing.T) {
	mux, _ := newNotificationRouteMux(t, 100, false)
	rr := doNotification(mux, notifRoute{http.MethodPut, "/v1/users/me/push-tokens", `{"token":"t","platform":"ios"}`}, true)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (a token without sid); body %s", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control on 401 = %q, want no-store", got)
	}
}

func TestRegisterNotificationRoutes_RateLimitPerGroup(t *testing.T) {
	mux, uc := newNotificationRouteMux(t, 2, true)

	// Read budget: two reads pass, the third is 429 with Retry-After.
	for i := 0; i < 2; i++ {
		if rr := doNotification(mux, notificationRoutes[0], true); rr.Code != http.StatusOK {
			t.Fatalf("read %d: %d, want 200", i+1, rr.Code)
		}
	}
	before := uc.calls
	rr := doNotification(mux, notificationRoutes[0], true)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("third read: %d, want 429", rr.Code)
	}
	if rr.Header().Get("Retry-After") == "" {
		t.Error("a 429 must carry Retry-After")
	}
	if got := rr.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control on 429 = %q, want no-store", got)
	}
	if uc.calls != before {
		t.Error("a limited request must not reach the use case")
	}

	// A different group keeps its own budget.
	if rr := doNotification(mux, notificationRoutes[5], true); rr.Code != http.StatusOK {
		t.Fatalf("settings PATCH after read budget exhausted: %d, want 200", rr.Code)
	}
}
