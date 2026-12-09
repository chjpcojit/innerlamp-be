package domain

import "context"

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
