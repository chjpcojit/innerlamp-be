package main

import (
	"net/http"

	deliveryhttp "chjpcoj.com.innerlamp/services/appService/delivery/http"
)

// registerNotificationRoutes mounts the eight inbox/settings/token routes. Each
// one is wrapped no-store → auth → per-account rate limit → handler:
//
//   - no-store outermost, so the 401 and 429 the wrappers write carry it too;
//   - auth before the limiter, because the limiter keys on the token's account;
//   - one limiter per route group (read, write, token), shared inside a group.
//
// It is a function (not inline in main) so cmd's tests assert the wiring main
// actually uses.
func registerNotificationRoutes(
	mux *http.ServeMux,
	auth func(http.HandlerFunc) http.HandlerFunc,
	noStore deliveryhttp.NoStore,
	readLimit, writeLimit, tokenLimit *deliveryhttp.UserRateLimit,
	h *deliveryhttp.NotificationHandler,
) {
	guard := func(limit *deliveryhttp.UserRateLimit, next http.HandlerFunc) http.HandlerFunc {
		return noStore.WrapFunc(auth(limit.WrapFunc(next)))
	}
	mux.HandleFunc("GET /v1/notifications", guard(readLimit, h.List))
	mux.HandleFunc("GET /v1/notifications/unread-count", guard(readLimit, h.UnreadCount))
	mux.HandleFunc("POST /v1/notifications/{id}/read", guard(writeLimit, h.MarkRead))
	mux.HandleFunc("POST /v1/notifications/read-all", guard(writeLimit, h.MarkAllRead))
	mux.HandleFunc("GET /v1/users/me/notification-settings", guard(readLimit, h.GetSettings))
	mux.HandleFunc("PATCH /v1/users/me/notification-settings", guard(writeLimit, h.PatchSettings))
	mux.HandleFunc("PUT /v1/users/me/push-tokens", guard(tokenLimit, h.RegisterToken))
	mux.HandleFunc("DELETE /v1/users/me/push-tokens", guard(tokenLimit, h.DeleteToken))
}
