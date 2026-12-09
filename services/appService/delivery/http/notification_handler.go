package http

import (
	"context"
	"net/http"
	"strconv"
	"time"

	jwtcontext "chjpcoj.com.innerlamp/pkg/jwt/context"
	"chjpcoj.com.innerlamp/pkg/utils"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

// notificationUsecase is the subset of *usecase.NotificationUsecase the handler
// needs, declared here (the consumer) so it is tested with a fake.
type notificationUsecase interface {
	List(ctx context.Context, userID int64, limit *string, cursor string) (*domain.NotificationPage, error)
	UnreadCount(ctx context.Context, userID int64) (int, error)
	MarkRead(ctx context.Context, userID, id int64) (*time.Time, error)
	MarkAllRead(ctx context.Context, userID int64) (int64, error)
	GetSettings(ctx context.Context, userID int64) (bool, error)
	UpdateSettings(ctx context.Context, userID int64, enabled *bool) (bool, error)
	RegisterToken(ctx context.Context, userID int64, sessionID string, in domain.PushTokenInput) (*domain.PushToken, error)
	DeleteToken(ctx context.Context, userID int64, token string) (bool, error)
}

// NotificationHandler serves the inbox, its read state, the account push switch
// and push-token registration. Every route is wrapped by auth + the account
// rate limit; the caller is always the token's user and never a path/body id.
type NotificationHandler struct {
	usecase notificationUsecase
}

// NewNotificationHandler wires the handler.
func NewNotificationHandler(usecase notificationUsecase) *NotificationHandler {
	return &NotificationHandler{usecase: usecase}
}

type notificationTargetResponse struct {
	Type string `json:"type"`
	ID   int64  `json:"id"`
}

// notificationResponse is the contract's Notification: target is nested
// {type,id}, target_date is a sibling, and no internal columns are exposed.
type notificationResponse struct {
	ID         int64                       `json:"id"`
	Type       string                      `json:"type"`
	Title      string                      `json:"title"`
	Body       string                      `json:"body"`
	Target     *notificationTargetResponse `json:"target"`
	TargetDate *string                     `json:"target_date"`
	ReadAt     *time.Time                  `json:"read_at"`
	CreatedAt  time.Time                   `json:"created_at"`
}

type notificationPageResponse struct {
	Items      []notificationResponse `json:"items"`
	Month      *string                `json:"month"`
	HasMore    bool                   `json:"has_more"`
	NextCursor *string                `json:"next_cursor"`
}

type unreadCountResponse struct {
	UnreadCount int `json:"unread_count"`
}

type markReadResponse struct {
	ID     int64     `json:"id"`
	ReadAt time.Time `json:"read_at"`
}

type readAllResponse struct {
	Updated int64 `json:"updated"`
}

type notificationSettingsResponse struct {
	PushEnabled bool `json:"push_enabled"`
}

type pushTokenResponse struct {
	Registered bool `json:"registered"`
}

type pushTokenDeleteResponse struct {
	Deleted bool `json:"deleted"`
}

func newNotificationResponse(n domain.Notification) notificationResponse {
	r := notificationResponse{
		ID: n.ID, Type: string(n.Type), Title: n.Title, Body: n.Body,
		ReadAt: utcOrNil(n.ReadAt), CreatedAt: n.CreatedAt.UTC(),
	}
	if n.Target != nil {
		r.Target = &notificationTargetResponse{Type: n.Target.Type, ID: n.Target.ID}
		if n.Target.Date != nil {
			d := n.Target.Date.Format(time.DateOnly)
			r.TargetDate = &d
		}
	}
	return r
}

func utcOrNil(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}

func (h *NotificationHandler) respond(w http.ResponseWriter, r *http.Request, data any, err error) {
	if err != nil {
		writeDomainError(w, err)
		return
	}
	utils.WriteSuccessResponse(w, data)
}

// ParseLimit returns the raw limit query: nil when absent, a pointer to the
// value (possibly empty) when present. The use case owns the numeric rules.
func parseLimit(r *http.Request) *string {
	values, ok := r.URL.Query()["limit"]
	if !ok || len(values) == 0 {
		return nil
	}
	v := values[0]
	return &v
}

// List serves GET /v1/notifications?limit=&cursor=.
func (h *NotificationHandler) List(w http.ResponseWriter, r *http.Request) {
	userID, ok := currentUserID(w, r)
	if !ok {
		return
	}
	page, err := h.usecase.List(r.Context(), userID, parseLimit(r), r.URL.Query().Get("cursor"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := notificationPageResponse{
		Items: make([]notificationResponse, 0, len(page.Items)),
		Month: page.Month, HasMore: page.HasMore, NextCursor: page.NextCursor,
	}
	for _, n := range page.Items {
		out.Items = append(out.Items, newNotificationResponse(n))
	}
	utils.WriteSuccessResponse(w, out)
}

// UnreadCount serves GET /v1/notifications/unread-count.
func (h *NotificationHandler) UnreadCount(w http.ResponseWriter, r *http.Request) {
	userID, ok := currentUserID(w, r)
	if !ok {
		return
	}
	n, err := h.usecase.UnreadCount(r.Context(), userID)
	h.respond(w, r, unreadCountResponse{UnreadCount: n}, err)
}

// notificationID parses {id}; anything that is not a positive integer is the
// same 404 as a missing row.
func notificationID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeDomainError(w, domain.ErrNotificationNotFound)
		return 0, false
	}
	return id, true
}

// MarkRead serves POST /v1/notifications/{id}/read.
func (h *NotificationHandler) MarkRead(w http.ResponseWriter, r *http.Request) {
	userID, ok := currentUserID(w, r)
	if !ok {
		return
	}
	id, ok := notificationID(w, r)
	if !ok {
		return
	}
	readAt, err := h.usecase.MarkRead(r.Context(), userID, id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if readAt == nil {
		writeDomainError(w, domain.ErrNotificationNotFound)
		return
	}
	utils.WriteSuccessResponse(w, markReadResponse{ID: id, ReadAt: readAt.UTC()})
}

// MarkAllRead serves POST /v1/notifications/read-all.
func (h *NotificationHandler) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	userID, ok := currentUserID(w, r)
	if !ok {
		return
	}
	updated, err := h.usecase.MarkAllRead(r.Context(), userID)
	h.respond(w, r, readAllResponse{Updated: updated}, err)
}

// GetSettings serves GET /v1/users/me/notification-settings.
func (h *NotificationHandler) GetSettings(w http.ResponseWriter, r *http.Request) {
	userID, ok := currentUserID(w, r)
	if !ok {
		return
	}
	enabled, err := h.usecase.GetSettings(r.Context(), userID)
	h.respond(w, r, notificationSettingsResponse{PushEnabled: enabled}, err)
}

// notificationSettingsPatch is the PATCH body: only push_enabled, and its
// absence is distinguishable from false.
type notificationSettingsPatch struct {
	PushEnabled *bool `json:"push_enabled"`
}

// PatchSettings serves PATCH /v1/users/me/notification-settings. AC24: every
// malformed body (empty object, unknown key, non-boolean) names push_enabled.
func (h *NotificationHandler) PatchSettings(w http.ResponseWriter, r *http.Request) {
	userID, ok := currentUserID(w, r)
	if !ok {
		return
	}
	var req notificationSettingsPatch
	if err := utils.DecodeJSONBodyStrict(r, &req); err != nil {
		utils.WriteValidationError(w, "VALIDATION_ERROR", "push_enabled is required and must be a boolean",
			map[string]any{"field": "push_enabled"})
		return
	}
	if req.PushEnabled == nil {
		utils.WriteValidationError(w, "VALIDATION_ERROR", "push_enabled is required and must be a boolean",
			map[string]any{"field": "push_enabled"})
		return
	}
	enabled, err := h.usecase.UpdateSettings(r.Context(), userID, req.PushEnabled)
	h.respond(w, r, notificationSettingsResponse{PushEnabled: enabled}, err)
}

// pushTokenRequest is the PUT body.
type pushTokenRequest struct {
	Token      string  `json:"token"`
	Platform   string  `json:"platform"`
	DeviceName *string `json:"device_name"`
}

// pushTokenDeleteRequest is the DELETE body; the token never goes in the URL.
type pushTokenDeleteRequest struct {
	Token string `json:"token"`
}

// currentSessionID reads the access token's sid. A token without one is a 401;
// the use case answers domain.ErrMissingSession, mapped there.
func currentSessionID(r *http.Request) string {
	claims, ok := jwtcontext.GetClaims(r.Context())
	if !ok {
		return ""
	}
	sid, _ := claims.Extra["sid"].(string)
	return sid
}

// RegisterToken serves PUT /v1/users/me/push-tokens.
func (h *NotificationHandler) RegisterToken(w http.ResponseWriter, r *http.Request) {
	userID, ok := currentUserID(w, r)
	if !ok {
		return
	}
	var req pushTokenRequest
	if err := utils.DecodeJSONBodyStrict(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	_, err := h.usecase.RegisterToken(r.Context(), userID, currentSessionID(r), domain.PushTokenInput{
		Token: req.Token, Platform: domain.PushPlatform(req.Platform), DeviceName: req.DeviceName,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	utils.WriteSuccessResponse(w, pushTokenResponse{Registered: true})
}

// DeleteToken serves DELETE /v1/users/me/push-tokens with the token in the body.
func (h *NotificationHandler) DeleteToken(w http.ResponseWriter, r *http.Request) {
	userID, ok := currentUserID(w, r)
	if !ok {
		return
	}
	var req pushTokenDeleteRequest
	if err := utils.DecodeJSONBodyStrict(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	deleted, err := h.usecase.DeleteToken(r.Context(), userID, req.Token)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	utils.WriteSuccessResponse(w, pushTokenDeleteResponse{Deleted: deleted})
}
