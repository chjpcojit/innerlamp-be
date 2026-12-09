package domain

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// Relationship is how the deceased relates to the memorial's owner. The set is
// fixed by the memorials.relationship CHECK, so these constants are schema, not
// configuration.
type Relationship string

const (
	RelationshipGrandfatherPaternal Relationship = "GRANDFATHER_PATERNAL" // ông nội
	RelationshipGrandfatherMaternal Relationship = "GRANDFATHER_MATERNAL" // ông ngoại
	RelationshipGrandmotherPaternal Relationship = "GRANDMOTHER_PATERNAL" // bà nội
	RelationshipGrandmotherMaternal Relationship = "GRANDMOTHER_MATERNAL" // bà ngoại
	RelationshipFather              Relationship = "FATHER"               // cha
	RelationshipMother              Relationship = "MOTHER"               // mẹ
	RelationshipSpouse              Relationship = "SPOUSE"               // vợ/chồng
	RelationshipSibling             Relationship = "SIBLING"              // anh chị em
	RelationshipChild               Relationship = "CHILD"                // con
	RelationshipOther               Relationship = "OTHER"                // khác
)

// Valid reports whether r is one of the ten allowed relationships.
func (r Relationship) Valid() bool {
	switch r {
	case RelationshipGrandfatherPaternal, RelationshipGrandfatherMaternal,
		RelationshipGrandmotherPaternal, RelationshipGrandmotherMaternal,
		RelationshipFather, RelationshipMother, RelationshipSpouse,
		RelationshipSibling, RelationshipChild, RelationshipOther:
		return true
	}
	return false
}

// DeathCalendar is the calendar the user typed the death date in. The server
// stores solar dates only when the year is known; the calendar is kept so the
// client can show the date back the way it was entered.
type DeathCalendar string

const (
	DeathCalendarSolar DeathCalendar = "solar"
	DeathCalendarLunar DeathCalendar = "lunar"
)

// Reminder is when the server reminds the user of an anniversary. The moment
// itself is computed in the account time zone (users.timezone, v4.0) and stored
// as Plan; the app no longer schedules it.
type Reminder struct {
	// DaysBefore is how many days before the anniversary to remind.
	DaysBefore int
	// Time is the wall-clock time "HH:mm" in the account time zone.
	Time string
}

// ReminderLeadChoices is the allowed lead set (AC9). It is a subset of the
// schema's 0..30 range because older rows may hold any value from 0 to 30;
// only new writes are checked against these choices.
var ReminderLeadChoices = []int{0, 1, 3, 7}

// ReminderTimeChoices is the allowed reminder time set (AC9).
var ReminderTimeChoices = []string{"06:00", "07:00", "12:00", "19:00"}

// PlanFunc computes m's reminder plan in loc. The repository calls it inside the
// transaction, after reading the account time zone under the users row lock, so
// the plan is based on the same zone the write commits with. m is passed in so
// the same function type also serves ReplanUser, which plans rows the caller has
// not seen yet. A nil plan means "no reminder" (AC35).
type PlanFunc func(m *Memorial, loc *time.Location) (*ReminderPlan, error)

// Memorial is one person in a user's death-anniversary book. It maps the
// memorials table.
//
// Plain data: no json/db tags — the wire shape is delivery's, the SQL shape is
// repository's.
//
// The death date has two mutually exclusive forms:
//   - year known:   DeathDate is the solar date; DeathDay/DeathMonth/DeathLeapMonth are nil.
//   - year unknown: DeathDate is nil; DeathDay/DeathMonth (and DeathLeapMonth) are in DeathCalendar.
type Memorial struct {
	ID     int64
	UserID int64

	FullName      string
	Relationship  Relationship
	DeathCalendar DeathCalendar

	DeathDate      *time.Time
	DeathDay       *int
	DeathMonth     *int
	DeathLeapMonth *bool

	// Note is nil when there is none.
	Note *string
	// PhotoObjectKey is the object key in the photo bucket; nil when there is
	// no photo.
	PhotoObjectKey *string

	// PhotoURL is a short-lived download URL derived from PhotoObjectKey. It is
	// filled by the use case on read and never stored.
	PhotoURL *string

	// Reminder is nil when the user set no reminder.
	Reminder *Reminder
	// Plan is the derived next reminder, nil while there is none (no reminder,
	// or a pre-v4.0 row the job's step J-2 has not planned yet). Read-only: the
	// API never returns it (AC17b).
	Plan *ReminderPlan

	CreatedAt time.Time
	UpdatedAt time.Time
}

// MemorialInput is what the user submits to create or replace a memorial: the
// raw request, before validation. Optional parts are pointers/empty strings so
// the use case can tell "absent" from "zero".
type MemorialInput struct {
	FullName      string
	Relationship  string
	DeathCalendar string

	// DeathDate is "YYYY-MM-DD" (solar) or "" when the year is unknown.
	DeathDate      string
	DeathDay       *int
	DeathMonth     *int
	DeathLeapMonth *bool

	Note *string

	Reminder *ReminderInput
}

// ReminderInput is the raw reminder object. DaysBefore is a pointer so a
// missing value is distinguishable from 0.
type ReminderInput struct {
	DaysBefore *int
	Time       string
}

var (
	// ErrMemorialNotFound — no memorial with this id belongs to this user. The
	// same error covers "does not exist" and "belongs to someone else", so a
	// caller cannot probe which ids exist.
	ErrMemorialNotFound = errors.New("memorial not found")

	// ErrMemorialLimitReached — the user already owns the maximum number of memorials.
	ErrMemorialLimitReached = errors.New("memorial limit reached")

	// ErrMemorialInvalid — a submitted field is not allowed. Use
	// MemorialValidationError to say which one; errors.Is still matches this.
	ErrMemorialInvalid = errors.New("invalid memorial")

	// ErrPhotoTooLarge — the uploaded photo is over the configured limit.
	ErrPhotoTooLarge = errors.New("memorial photo too large")

	// ErrPhotoUnsupportedType — the uploaded bytes are not JPEG, PNG or WebP.
	ErrPhotoUnsupportedType = errors.New("memorial photo type not supported")

	// ErrPhotoURLExpired — the object store rejected a signed photo URL as
	// expired. The client must ask for a fresh URL; the answer is 403, not 400,
	// so a proxy knows to refresh instead of treating the photo as gone.
	ErrPhotoURLExpired = errors.New("memorial photo url expired")
)

// MemorialValidationError names the request field that was rejected and why.
type MemorialValidationError struct {
	// Field is the request field path, e.g. "full_name" or "reminder.time".
	Field   string
	Message string
}

func (e *MemorialValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

// Unwrap lets errors.Is(err, ErrMemorialInvalid) match.
func (e *MemorialValidationError) Unwrap() error { return ErrMemorialInvalid }

// MemorialRepository is the port the memorial use case stores through.
//
// Every single-row method takes the owner's userID as well as the id, and the
// repository must filter on both: ownership is enforced where the data is read,
// not only above it. A row that exists but belongs to another user is reported
// as ErrMemorialNotFound.
type MemorialRepository interface {
	// Create inserts m (ID, CreatedAt and UpdatedAt are ignored and filled in)
	// unless the user already owns max memorials, atomically — concurrent calls
	// for one user can never exceed max. Returns ErrMemorialLimitReached then.
	// The account time zone is read under the users row lock and plan is called
	// before the insert, in the same transaction (AC34, AC35).
	Create(ctx context.Context, m *Memorial, max int, plan PlanFunc) (*Memorial, error)

	// ListByUser returns the user's memorials by created_at DESC, id DESC.
	ListByUser(ctx context.Context, userID int64) ([]Memorial, error)

	// FindByIDAndUser returns the memorial or ErrMemorialNotFound.
	FindByIDAndUser(ctx context.Context, id, userID int64) (*Memorial, error)

	// Update replaces the editable fields of m (looked up by m.ID and m.UserID),
	// re-plans the reminder in one transaction, refreshes UpdatedAt and returns
	// the stored row, or ErrMemorialNotFound. It never touches the owner,
	// created_at or the photo.
	Update(ctx context.Context, m *Memorial, plan PlanFunc) (*Memorial, error)

	// ReplanUser recomputes next_* for every one of the user's memorials that
	// has a reminder, in one transaction, after reading the account time zone
	// (AC37). A failure rolls the whole batch back.
	ReplanUser(ctx context.Context, userID int64, plan PlanFunc) error

	// Delete removes the memorial and returns its photo object key (nil when
	// there was no photo), or ErrMemorialNotFound.
	Delete(ctx context.Context, id, userID int64) (*string, error)

	// SetPhotoKey replaces the photo object key (nil clears it) and returns the
	// previous key, or ErrMemorialNotFound. It never touches the other fields.
	SetPhotoKey(ctx context.Context, id, userID int64, key *string) (*string, error)
}

// MemorialPhotoStore is the object store behind a memorial photo. The adapter
// owns the bucket and prefix; the use case passes the full object key.
type MemorialPhotoStore interface {
	// Put writes size bytes from r at key with contentType.
	Put(ctx context.Context, key string, r io.Reader, contentType string, size int64) error

	// Delete removes key. Deleting a missing key is not an error.
	Delete(ctx context.Context, key string) error

	// SignedURL returns a GET URL for key valid for ttl.
	SignedURL(ctx context.Context, key string, ttl time.Duration) (string, error)
}
