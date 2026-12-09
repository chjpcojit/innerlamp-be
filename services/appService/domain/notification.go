package domain

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Notification is one message in a user's in-app inbox. It maps the notifications table.
//
// Plain data: no JSON/db tags — the wire shape is delivery's, the SQL shape is repository's.
type Notification struct {
	ID     int64
	UserID int64

	Type  NotificationType
	Title string
	Body  string

	// Target is the entity this notification is about, nil when it is about
	// nothing in particular (the FCM data then has no target_* keys).
	Target *Target

	// IdempotencyKey makes a producer retry safe; unique per user.
	IdempotencyKey string

	// ReadAt is nil while the notification is unread.
	ReadAt *time.Time
	// CreatedAt is the server time the row was inserted.
	CreatedAt time.Time
}

// NotificationType is the product kind of a notification. There is deliberately
// no database CHECK: adding one is a product change, not a migration
// (BR-NTF-09).
type NotificationType string

const (
	// NotificationTypeMemorialReminder — a memorial anniversary reminder.
	NotificationTypeMemorialReminder NotificationType = "memorial_reminder"
)

// Target names the entity a notification is about. It is polymorphic: the
// producer owns the meaning of Type and ID, and there is no foreign key.
type Target struct {
	Type string
	ID   int64
	// Date is the date the notification is about (the anniversary date for a
	// memorial reminder), nil when the target has no such date.
	Date *time.Time
}

// DispatchNotification is a committed notification together with the owner's
// account push switch, read by GetForDispatch for one dispatch attempt.
type DispatchNotification struct {
	Notification
	PushEnabled bool
}

// NewNotification is what a producer hands to NotificationWriter.InsertTx. The
// producer supplies the owner, the copy and the idempotency key; InsertTx
// applies the generic column limits.
type NewNotification struct {
	UserID         int64
	Type           NotificationType
	Title          string
	Body           string
	TargetType     *string
	TargetID       *int64
	TargetDate     *time.Time
	IdempotencyKey string
}

// Limits fixed by the notifications columns and the contract.
const (
	notificationTypeMax           = 32
	notificationTargetTypeMax     = 32
	notificationTitleMax          = 120
	notificationBodyMax           = 500
	notificationIdempotencyKeyMax = 200
)

var (
	// ErrNotificationNotFound — no notification with this id belongs to this
	// user. Missing and foreign rows answer identically (uniform 404).
	ErrNotificationNotFound = errors.New("notification not found")

	// ErrMissingSession — a token registration arrived without a session id in
	// the access token. The delivery layer answers 401: a valid session token
	// always carries one.
	ErrMissingSession = errors.New("missing session")

	// ErrInvalidPushSetting — the account push switch was absent or not a
	// boolean. The delivery layer answers 400 VALIDATION_ERROR with
	// details.field = "push_enabled" (AC24).
	ErrInvalidPushSetting = errors.New("invalid push setting")

	// ErrInvalidNotification — a producer built a notification that violates a
	// generic limit or the target shape. This is a server bug, not user input;
	// the producer logs its ids and rolls back.
	ErrInvalidNotification = errors.New("invalid notification")
)

// NotificationValidationError names the field that made a notification invalid.
type NotificationValidationError struct {
	Field   string
	Message string
}

func (e *NotificationValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

// Unwrap lets errors.Is(err, ErrInvalidNotification) match.
func (e *NotificationValidationError) Unwrap() error { return ErrInvalidNotification }

func invalidNotification(field, message string) error {
	return &NotificationValidationError{Field: field, Message: message}
}

// PushSettingError names the rejected settings field. It unwraps to
// ErrInvalidPushSetting so delivery maps it in one place.
type PushSettingError struct {
	Field   string
	Message string
}

func (e *PushSettingError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func (e *PushSettingError) Unwrap() error { return ErrInvalidPushSetting }

// InvalidPushSetting builds the one settings error this feature has: the
// missing/not-boolean push_enabled field (AC24).
func InvalidPushSetting(message string) error {
	return &PushSettingError{Field: "push_enabled", Message: message}
}

// Validate applies the generic limits shared by every producer. Copy and key
// content are the producer's responsibility; only shape and length are here.
func (n NewNotification) Validate() error {
	if n.UserID < 1 {
		return invalidNotification("user_id", "user_id is required")
	}
	switch n.Type {
	case NotificationTypeMemorialReminder:
	default:
		return invalidNotification("type", "type is not a known notification type")
	}
	if utf8.RuneCountInString(string(n.Type)) > notificationTypeMax {
		return invalidNotification("type", fmt.Sprintf("type must be at most %d characters", notificationTypeMax))
	}
	if strings.TrimSpace(n.Title) == "" {
		return invalidNotification("title", "title is required")
	}
	if utf8.RuneCountInString(n.Title) > notificationTitleMax {
		return invalidNotification("title", fmt.Sprintf("title must be at most %d characters", notificationTitleMax))
	}
	if strings.TrimSpace(n.Body) == "" {
		return invalidNotification("body", "body is required")
	}
	if utf8.RuneCountInString(n.Body) > notificationBodyMax {
		return invalidNotification("body", fmt.Sprintf("body must be at most %d characters", notificationBodyMax))
	}
	if n.IdempotencyKey == "" {
		return invalidNotification("idempotency_key", "idempotency_key is required")
	}
	if utf8.RuneCountInString(n.IdempotencyKey) > notificationIdempotencyKeyMax {
		return invalidNotification("idempotency_key",
			fmt.Sprintf("idempotency_key must be at most %d characters", notificationIdempotencyKeyMax))
	}

	// target_type and target_id are all-or-none; target_date needs a target.
	if (n.TargetType == nil) != (n.TargetID == nil) {
		return invalidNotification("target", "target_type and target_id must be set together")
	}
	if n.TargetDate != nil && n.TargetType == nil {
		return invalidNotification("target_date", "target_date requires a target")
	}
	if n.TargetType != nil {
		if strings.TrimSpace(*n.TargetType) == "" {
			return invalidNotification("target_type", "target_type must not be blank")
		}
		if utf8.RuneCountInString(*n.TargetType) > notificationTargetTypeMax {
			return invalidNotification("target_type",
				fmt.Sprintf("target_type must be at most %d characters", notificationTargetTypeMax))
		}
	}
	return nil
}

// NotificationPage is one page of the inbox. Items are newest first; Month is
// the page's local calendar month as "YYYY-MM" (nil when the inbox is empty);
// HasMore and NextCursor are filled by the use case, never the repository.
type NotificationPage struct {
	Items      []Notification
	Month      *string
	HasMore    bool
	NextCursor *string
}

// NotificationCursor is the keyset position inside a month. CreatedAt is nil
// for a cursor that starts an older month.
type NotificationCursor struct {
	Month     string
	CreatedAt *time.Time
	ID        int64
}

// NotificationRepository is the read/state port of the inbox. Every method is
// scoped by userID; a foreign row is reported exactly like a missing one.
type NotificationRepository interface {
	// UserTimezone returns users.timezone, the zone a page month is cut in.
	UserTimezone(ctx context.Context, userID int64) (string, error)

	// ListPage returns rows of one local month ordered by created_at DESC, id
	// DESC, at most limit+1 of them (the extra row tells the use case there is
	// a next page). hasOlder reports whether a row exists below monthStart.
	ListPage(ctx context.Context, userID int64, monthStart, monthEnd time.Time, after *NotificationCursor, limit int) (items []Notification, hasOlder bool, err error)

	// NewestCreatedAt returns the newest notification's created_at, nil when the
	// user has none. It chooses the newest month for a first page.
	NewestCreatedAt(ctx context.Context, userID int64) (*time.Time, error)

	// NextOlderMonth returns the newest created_at strictly before before, nil
	// when no older notification exists.
	NextOlderMonth(ctx context.Context, userID int64, before time.Time) (*time.Time, error)

	// UnreadCount counts the user's unread notifications.
	UnreadCount(ctx context.Context, userID int64) (int, error)

	// MarkRead sets read_at when the row is still unread and returns the stored
	// value. An already-read row returns its stored read_at; a missing or
	// foreign row returns ErrNotificationNotFound.
	MarkRead(ctx context.Context, userID, id int64, at time.Time) (*time.Time, error)

	// MarkAllRead marks every unread notification of the user and returns how
	// many rows changed (0 is valid).
	MarkAllRead(ctx context.Context, userID int64, at time.Time) (int64, error)

	// GetForDispatch loads a committed notification together with the owner's
	// push switch, or ErrNotificationNotFound.
	GetForDispatch(ctx context.Context, id int64) (*DispatchNotification, error)
}

// NotificationSettingsRepository is the account-level push switch.
type NotificationSettingsRepository interface {
	// GetSettings returns users.push_notifications_enabled.
	GetSettings(ctx context.Context, userID int64) (bool, error)

	// UpdateSettings stores the switch and returns the stored value.
	UpdateSettings(ctx context.Context, userID int64, enabled bool) (bool, error)
}

// NotificationWriter is the producer-facing write port. Both methods take the
// caller's transaction and never begin, commit or roll back one.
type NotificationWriter interface {
	// InsertTx inserts n, or returns the existing row when (user_id,
	// idempotency_key) already exists. created is false then, and the existing
	// row is never updated.
	InsertTx(ctx context.Context, tx *sql.Tx, n NewNotification) (id int64, created bool, err error)
}

// NotificationDeleter removes a target's notifications inside the producer's
// transaction that deletes the target (no foreign key exists on target_id).
type NotificationDeleter interface {
	DeleteByTargetTx(ctx context.Context, tx *sql.Tx, userID int64, targetType string, targetID int64) (int64, error)
}
