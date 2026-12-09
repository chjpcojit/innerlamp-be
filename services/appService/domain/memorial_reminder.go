package domain

import (
	"context"
	"time"
)

// MemorialReminderReplanner recomputes a user's reminder plans after the account
// time zone changed (AC37). It is the port the profile use case calls, so the
// profile module does not import the memorial use case.
//
// The job ports of Phase 10 (MemorialReminderStore, ReminderPusher) live in this
// file too; they are added with Phase 10, which is blocked on the notification
// feature (ADR-0001).
type MemorialReminderReplanner interface {
	ReplanUser(ctx context.Context, userID int64) error
}

// DueReminder is one memorial whose next reminder is due, together with the
// account zone the decision is made in.
type DueReminder struct {
	Memorial Memorial
	Location *time.Location
}

// DueDecision is what the job decides inside the row's transaction.
type DueDecision struct {
	// Deliver is ShouldDeliver's answer.
	Deliver bool
	// Notice is the inbox row to write when Deliver is true.
	Notice *MemorialReminderNotice
	// Next is the rolled-forward plan; required on every due row.
	Next *ReminderPlan
}

// DueHandler is the pure decision callback ProcessNextDue calls while holding
// the memorial's row lock.
type DueHandler func(due DueReminder) (DueDecision, error)

// DueResult is what happened to one due row.
type DueResult int

const (
	// DueNone — no due row was left.
	DueNone DueResult = iota
	// DueSent — a new inbox row was written.
	DueSent
	// DueAlreadySent — the idempotency key already had a row; the plan rolled.
	DueAlreadySent
	// DueSkippedLate — the anniversary day had ended; no inbox row.
	DueSkippedLate
	// DueFailed — the row's transaction rolled back; it stays due.
	DueFailed
)

func (r DueResult) String() string {
	switch r {
	case DueNone:
		return "none"
	case DueSent:
		return "sent"
	case DueAlreadySent:
		return "already_sent"
	case DueSkippedLate:
		return "skipped_late"
	case DueFailed:
		return "failed"
	default:
		return "unknown"
	}
}

// DueOutcome is one ProcessNextDue result. NotificationID is set when a row was
// inserted or already existed, so the job can push it after the commit.
type DueOutcome struct {
	Result         DueResult
	MemorialID     int64
	NotificationID int64
}

// MemorialReminderNotice is the inbox row the job writes. It carries only the
// relationship and the days left (NFR-MEM-02): never the relative's name, note
// or photo.
type MemorialReminderNotice struct {
	UserID          int64
	MemorialID      int64
	Title           string
	Body            string
	AnniversaryDate time.Time
	Relationship    Relationship
	DaysLeft        int
	IdempotencyKey  string
}

// MemorialReminderStore is the job's persistence port.
type MemorialReminderStore interface {
	// PlanUnplanned plans one batch of reminded memorials that have no plan
	// (step J-2) and returns how many it planned.
	PlanUnplanned(ctx context.Context, limit int, exclude []int64, plan PlanFunc) (planned int, failed []int64, err error)

	// ProcessNextDue claims at most one due memorial with FOR UPDATE SKIP
	// LOCKED, calls handle, writes the inbox row and rolls the plan forward in
	// one transaction (steps J-3..J-6), then commits.
	ProcessNextDue(ctx context.Context, now time.Time, exclude []int64, handle DueHandler) (DueOutcome, error)

	// OverdueCount counts rows still due more than an hour ago (AC45).
	OverdueCount(ctx context.Context, before time.Time) (int, error)
}

// NotificationDispatcher is the post-commit push port implemented by the
// notification use case. A failure is logged by the job and changes nothing.
type NotificationDispatcher interface {
	Dispatch(ctx context.Context, notificationID int64) error
}
