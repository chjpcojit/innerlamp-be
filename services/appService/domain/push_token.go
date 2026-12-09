package domain

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// PushPlatform is the app platform a push address belongs to. It is fixed by
// the user_push_tokens CHECK, so these constants are schema, not configuration.
type PushPlatform string

const (
	PushPlatformIOS     PushPlatform = "ios"
	PushPlatformAndroid PushPlatform = "android"
)

// PushToken is one registered FCM address. Token is globally unique: one app
// install belongs to one account. Registering it elsewhere moves the row only
// after the old account's session is revoked or expired; otherwise the
// repository returns ErrPushTokenConflict.
type PushToken struct {
	ID        int64
	UserID    int64
	SessionID string
	Token     string
	Platform  PushPlatform
	// DeviceName is a human label the app sent, nil when absent.
	DeviceName *string
	CreatedAt  time.Time
	LastSeenAt time.Time
}

// PushTokenInput is what a register request carries, after the token's owner
// and session have been added from the verified access token.
type PushTokenInput struct {
	UserID     int64
	SessionID  string
	Token      string
	Platform   PushPlatform
	DeviceName *string
}

// Limits fixed by the user_push_tokens columns.
const (
	pushTokenMax      = 512
	pushSessionIDMax  = 64
	pushDeviceNameMax = 128
)

var (
	// ErrInvalidPushToken — a token registration field is outside the schema
	// limits. The use case maps it to 400 VALIDATION_ERROR naming the field.
	ErrInvalidPushToken = errors.New("invalid push token")

	// ErrPushTokenConflict — the token belongs to another account whose session
	// is still active. The delivery layer answers 409 PUSH_TOKEN_CONFLICT and
	// the owner is not changed (AC28b).
	ErrPushTokenConflict = errors.New("push token belongs to another active account")
)

// PushTokenValidationError names the registration field that was rejected.
type PushTokenValidationError struct {
	Field   string
	Message string
}

func (e *PushTokenValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

// Unwrap lets errors.Is(err, ErrInvalidPushToken) match.
func (e *PushTokenValidationError) Unwrap() error { return ErrInvalidPushToken }

// Validate applies the shape limits of a registration (T-1). The token is
// opaque and is never trimmed beyond the outer whitespace the app may send;
// device_name is trimmed and a blank one becomes nil.
func (in *PushTokenInput) Validate() error {
	if in.UserID < 1 {
		return &PushTokenValidationError{Field: "user_id", Message: "user_id is required"}
	}
	if strings.TrimSpace(in.SessionID) == "" {
		return &PushTokenValidationError{Field: "session_id", Message: "session_id is required"}
	}
	if utf8.RuneCountInString(in.SessionID) > pushSessionIDMax {
		return &PushTokenValidationError{Field: "session_id", Message: "session_id is too long"}
	}
	token := strings.TrimSpace(in.Token)
	if token == "" {
		return &PushTokenValidationError{Field: "token", Message: "token is required"}
	}
	if utf8.RuneCountInString(token) > pushTokenMax {
		return &PushTokenValidationError{Field: "token",
			Message: fmt.Sprintf("token must be at most %d characters", pushTokenMax)}
	}
	in.Token = token

	if in.Platform != PushPlatformIOS && in.Platform != PushPlatformAndroid {
		return &PushTokenValidationError{Field: "platform", Message: "platform must be ios or android"}
	}

	if in.DeviceName != nil {
		name := strings.TrimSpace(*in.DeviceName)
		if utf8.RuneCountInString(name) > pushDeviceNameMax {
			return &PushTokenValidationError{Field: "device_name",
				Message: fmt.Sprintf("device_name must be at most %d characters", pushDeviceNameMax)}
		}
		if name == "" {
			in.DeviceName = nil
		} else {
			in.DeviceName = &name
		}
	}
	return nil
}

// PushTokenRepository is the device-address port.
type PushTokenRepository interface {
	// UpsertWithCap registers in.Token for in.UserID in one transaction that
	// locks the users row first, then evicts the oldest tokens above max for
	// that account. The same token registered to another account moves.
	UpsertWithCap(ctx context.Context, in PushTokenInput, max int) (*PushToken, error)

	// DeleteByToken removes the token when it belongs to the user and reports
	// whether a row was deleted (false is a valid idempotent answer).
	DeleteByToken(ctx context.Context, userID int64, token string) (bool, error)

	// DeleteByTokenID removes one token by row id, scoped to its owner. Dispatch
	// uses it when FCM says the address is no longer valid.
	DeleteByTokenID(ctx context.Context, userID, id int64) (bool, error)

	// ListActiveByUser returns the user's tokens whose session is active:
	// not revoked and not expired.
	ListActiveByUser(ctx context.Context, userID int64) ([]PushToken, error)

	// PruneInactiveSessions deletes tokens whose session is revoked or expired
	// and returns how many rows were removed.
	PruneInactiveSessions(ctx context.Context) (int64, error)
}
