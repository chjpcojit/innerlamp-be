package usecase

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"chjpcoj.com.innerlamp/pkg/logging"
	"chjpcoj.com.innerlamp/services/appService/config"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

// NotificationUsecase owns the inbox rules that are not SQL: limit and cursor
// parsing, the page month, page assembly, read state, the account switch and
// push-token registration. Clock is injectable for tests.
type NotificationUsecase struct {
	repo     domain.NotificationRepository
	settings domain.NotificationSettingsRepository
	tokens   domain.PushTokenRepository
	cfg      config.NotificationConfig
	logger   logging.Logger
	now      func() time.Time
}

// NewNotificationUsecase wires the inbox use case.
func NewNotificationUsecase(repo domain.NotificationRepository, settings domain.NotificationSettingsRepository,
	tokens domain.PushTokenRepository, cfg config.NotificationConfig, logger logging.Logger) *NotificationUsecase {
	return &NotificationUsecase{repo: repo, settings: settings, tokens: tokens, cfg: cfg, logger: logger, now: time.Now}
}

const (
	cursorVersion   = 1
	cursorMaxLength = 512
	defaultPageSize = 50
	maxPageSize     = 100
	defaultTokenCap = 10
)

var cursorMonthPattern = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

// cursorPayload is the opaque cursor's JSON, base64url-encoded without padding.
type cursorPayload struct {
	V         int        `json:"v"`
	Month     string     `json:"month"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	ID        int64      `json:"id"`
}

func encodeCursor(c domain.NotificationCursor) string {
	raw, err := json.Marshal(cursorPayload{V: cursorVersion, Month: c.Month, CreatedAt: c.CreatedAt, ID: c.ID})
	if err != nil {
		// Never happens with these field types; an empty cursor is still a valid
		// "no cursor" answer, and the page is unaffected.
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// decodeCursor validates the cursor against loc: the month must be a real
// YYYY-MM, and when it carries a position that position must belong to the
// month in the account's current zone. A cursor issued before a zone change is
// rejected so the client reloads from the newest page (AC6).
func decodeCursor(raw string, loc *time.Location) (domain.NotificationCursor, error) {
	if raw == "" || len(raw) > cursorMaxLength {
		return domain.NotificationCursor{}, domain.ErrInvalidCursor
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return domain.NotificationCursor{}, domain.ErrInvalidCursor
	}
	var p cursorPayload
	if err := json.Unmarshal(decoded, &p); err != nil {
		return domain.NotificationCursor{}, domain.ErrInvalidCursor
	}
	if p.V != cursorVersion || !cursorMonthPattern.MatchString(p.Month) {
		return domain.NotificationCursor{}, domain.ErrInvalidCursor
	}
	if p.CreatedAt == nil {
		if p.ID != 0 {
			return domain.NotificationCursor{}, domain.ErrInvalidCursor
		}
		return domain.NotificationCursor{Month: p.Month}, nil
	}
	if p.ID < 1 {
		return domain.NotificationCursor{}, domain.ErrInvalidCursor
	}
	if p.CreatedAt.In(loc).Format("2006-01") != p.Month {
		return domain.NotificationCursor{}, domain.ErrInvalidCursor
	}
	return domain.NotificationCursor{Month: p.Month, CreatedAt: p.CreatedAt, ID: p.ID}, nil
}

// pageLimit applies the configured default and cap. An explicitly empty limit
// is invalid; an omitted one is the default (Q-A3).
func (u *NotificationUsecase) pageLimit(raw *string) (int, error) {
	pageSize := u.cfg.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	capSize := u.cfg.MaxPageSize
	if capSize <= 0 {
		capSize = maxPageSize
	}
	if raw == nil {
		return pageSize, nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return 0, domain.ErrInvalidLimit
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, domain.ErrInvalidLimit
	}
	if n > capSize {
		n = capSize
	}
	return n, nil
}

// List returns one page of the inbox: one calendar month in the account's zone,
// newest first, keyset by (created_at, id). limit is the raw query value (nil =
// absent) and cursor the raw cursor ("" = absent).
func (u *NotificationUsecase) List(ctx context.Context, userID int64, limit *string, cursor string) (*domain.NotificationPage, error) {
	pageSize, err := u.pageLimit(limit)
	if err != nil {
		return nil, err
	}

	tz, err := u.repo.UserTimezone(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("notification list: timezone: %w", err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("notification list: load zone %q: %w", tz, err)
	}

	var (
		month string
		after *domain.NotificationCursor
	)
	cursor = strings.TrimSpace(cursor)
	if cursor != "" {
		c, err := decodeCursor(cursor, loc)
		if err != nil {
			return nil, err
		}
		month = c.Month
		after = &c
	} else {
		newest, err := u.repo.NewestCreatedAt(ctx, userID)
		if err != nil {
			return nil, fmt.Errorf("notification list: newest: %w", err)
		}
		if newest == nil {
			return &domain.NotificationPage{Items: []domain.Notification{}}, nil
		}
		month = monthOf(*newest, loc)
	}

	var (
		items    []domain.Notification
		hasOlder bool
		start    time.Time
	)
	// A cursor whose month became empty (its rows were deleted) continues with
	// the next older month; never return an empty page while an older row exists.
	for attempt := 0; attempt < 12; attempt++ {
		start, err = monthStart(month, loc)
		if err != nil {
			return nil, domain.ErrInvalidCursor
		}
		end := start.AddDate(0, 1, 0)
		items, hasOlder, err = u.repo.ListPage(ctx, userID, start, end, after, pageSize)
		if err != nil {
			return nil, fmt.Errorf("notification list: page: %w", err)
		}
		if len(items) > 0 || !hasOlder {
			break
		}
		older, err := u.repo.NextOlderMonth(ctx, userID, start)
		if err != nil {
			return nil, fmt.Errorf("notification list: older month: %w", err)
		}
		if older == nil {
			break
		}
		month = monthOf(*older, loc)
		after = nil
	}

	page := &domain.NotificationPage{Items: items, Month: &month}
	if page.Items == nil {
		page.Items = []domain.Notification{}
	}
	if len(items) > pageSize {
		page.Items = items[:pageSize]
		last := page.Items[len(page.Items)-1]
		next := encodeCursor(domain.NotificationCursor{Month: month, CreatedAt: &last.CreatedAt, ID: last.ID})
		page.HasMore = true
		page.NextCursor = &next
		return page, nil
	}

	if hasOlder {
		older, err := u.repo.NextOlderMonth(ctx, userID, start)
		if err != nil {
			return nil, fmt.Errorf("notification list: older month: %w", err)
		}
		if older != nil {
			next := encodeCursor(domain.NotificationCursor{Month: monthOf(*older, loc)})
			page.HasMore = true
			page.NextCursor = &next
		}
	}
	return page, nil
}

// monthOf is the calendar month of an instant in the account zone.
func monthOf(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("2006-01")
}

func monthStart(month string, loc *time.Location) (time.Time, error) {
	t, err := time.ParseInLocation("2006-01", month, loc)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc), nil
}

// UnreadCount is the badge number.
func (u *NotificationUsecase) UnreadCount(ctx context.Context, userID int64) (int, error) {
	n, err := u.repo.UnreadCount(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("unread count: %w", err)
	}
	return n, nil
}

// MarkRead marks one of the user's notifications read, idempotently, and
// returns the stored read_at.
func (u *NotificationUsecase) MarkRead(ctx context.Context, userID, id int64) (*time.Time, error) {
	at := u.now()
	readAt, err := u.repo.MarkRead(ctx, userID, id, at)
	if err != nil {
		return nil, fmt.Errorf("mark notification %d read: %w", id, err)
	}
	return readAt, nil
}

// MarkAllRead marks every unread notification of the user, including months the
// client has not loaded (AC18), and returns how many changed.
func (u *NotificationUsecase) MarkAllRead(ctx context.Context, userID int64) (int64, error) {
	n, err := u.repo.MarkAllRead(ctx, userID, u.now())
	if err != nil {
		return 0, fmt.Errorf("mark all notifications read: %w", err)
	}
	return n, nil
}

// GetSettings returns the account push switch.
func (u *NotificationUsecase) GetSettings(ctx context.Context, userID int64) (bool, error) {
	enabled, err := u.settings.GetSettings(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("get notification settings: %w", err)
	}
	return enabled, nil
}

// UpdateSettings stores the account push switch. A missing/not-boolean value is
// AC24's 400 with details.field = "push_enabled".
func (u *NotificationUsecase) UpdateSettings(ctx context.Context, userID int64, enabled *bool) (bool, error) {
	if enabled == nil {
		return false, domain.InvalidPushSetting("push_enabled is required and must be a boolean")
	}
	stored, err := u.settings.UpdateSettings(ctx, userID, *enabled)
	if err != nil {
		return false, fmt.Errorf("update notification settings: %w", err)
	}
	return stored, nil
}

// RegisterToken registers a device address for the token's account and session.
// The session id comes from the verified access token, never from the body.
func (u *NotificationUsecase) RegisterToken(ctx context.Context, userID int64, sessionID string, in domain.PushTokenInput) (*domain.PushToken, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, domain.ErrMissingSession
	}
	in.UserID = userID
	in.SessionID = sessionID
	if err := in.Validate(); err != nil {
		return nil, err
	}
	cap := u.cfg.MaxTokensPerUser
	if cap <= 0 {
		cap = defaultTokenCap
	}
	stored, err := u.tokens.UpsertWithCap(ctx, in, cap)
	if err != nil {
		return nil, fmt.Errorf("register push token: %w", err)
	}
	return stored, nil
}

// DeleteToken removes a token from the caller's account. A blank token is a
// validation error; deleting a token that is not registered is false, not an
// error.
func (u *NotificationUsecase) DeleteToken(ctx context.Context, userID int64, token string) (bool, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 512 {
		return false, &domain.PushTokenValidationError{Field: "token", Message: "token is required"}
	}
	deleted, err := u.tokens.DeleteByToken(ctx, userID, token)
	if err != nil {
		return false, fmt.Errorf("delete push token: %w", err)
	}
	return deleted, nil
}
