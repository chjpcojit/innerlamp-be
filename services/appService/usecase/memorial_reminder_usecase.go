package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"chjpcoj.com.innerlamp/pkg/logging"
	"chjpcoj.com.innerlamp/pkg/push"
	"chjpcoj.com.innerlamp/services/appService/config"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

// RunStats is one job run's counters (AC45).
type RunStats struct {
	Planned     int
	Claimed     int
	Sent        int
	SkippedLate int
	AlreadySent int
	Failed      int
	Overdue1h   int
}

// MemorialReminderJob is the hourly reminder producer: it plans unplanned
// entries (J-2), processes due ones one transaction at a time (J-3..J-6) and
// pushes the created inbox rows after their commits (J-7).
type MemorialReminderJob struct {
	store      domain.MemorialReminderStore
	dispatcher domain.NotificationDispatcher
	pruner     SessionPruner
	cfg        config.MemorialConfig
	logger     logging.Logger
}

// SessionPruner removes push tokens whose session is revoked or expired. It is
// optional so unit tests need no token repository.
type SessionPruner interface {
	PruneInactiveSessions(ctx context.Context) (int64, error)
}

// NewMemorialReminderJob wires the job. dispatcher may be nil in tests that do
// not exercise push; production always passes one.
func NewMemorialReminderJob(store domain.MemorialReminderStore, dispatcher domain.NotificationDispatcher,
	cfg config.MemorialConfig, logger logging.Logger) *MemorialReminderJob {
	return &MemorialReminderJob{store: store, dispatcher: dispatcher, cfg: cfg, logger: logger}
}

// WithSessionPruner prunes dead push addresses once at the start of every run.
func (j *MemorialReminderJob) WithSessionPruner(p SessionPruner) *MemorialReminderJob {
	j.pruner = p
	return j
}

// Run executes one hourly pass. An individual entry's failure never stops the
// pass (AC44): it is counted, excluded for the rest of this run, and retried by
// the next one. A load/DB failure with no row in hand is returned to the caller.
func (j *MemorialReminderJob) Run(ctx context.Context, now time.Time) (RunStats, error) {
	var stats RunStats
	failedIDs := make([]int64, 0)
	if j.pruner != nil {
		if n, err := j.pruner.PruneInactiveSessions(ctx); err != nil {
			j.logger.WithContext(ctx).WithError(err).Warn("memorial reminder token prune failed")
		} else if n > 0 {
			j.logger.WithContext(ctx).Info("memorial reminder pruned inactive tokens", "count", n)
		}
	}
	plan := func(m *domain.Memorial, loc *time.Location) (*domain.ReminderPlan, error) {
		next, err := domain.PlanReminder(m, loc, now, now.In(loc))
		if err != nil {
			return nil, err
		}
		return &next, nil
	}

	// J-2: plan entries that have no plan yet (rows written before v4.0, or a
	// failed earlier replan), batch by batch.
	for {
		n, failed, err := j.store.PlanUnplanned(ctx, j.cfg.Reminder.PlanBatch, failedIDs, plan)
		if err != nil {
			stats.Failed++
			j.logger.WithContext(ctx).WithError(err).Warn("memorial reminder planning batch failed")
			break
		}
		stats.Planned += n
		stats.Failed += len(failed)
		if len(failed) > 0 {
			j.logger.WithContext(ctx).Warn("memorial reminder planning skipped rows", "memorial_ids", failed)
		}
		failedIDs = append(failedIDs, failed...)
		if n == 0 && len(failed) == 0 {
			break
		}
	}

	// J-3..J-7: one due entry per transaction, bounded by MaxPerRun.
	stoppedAtMax := false
	attempts := 0
	for attempts < j.cfg.Reminder.MaxPerRun {
		outcome, err := j.store.ProcessNextDue(ctx, now, failedIDs, func(due domain.DueReminder) (domain.DueDecision, error) {
			return j.decide(due, now)
		})
		if err != nil {
			if outcome.MemorialID == 0 {
				// Nothing was locked, so retrying immediately would spin. Let the
				// next hourly run try again.
				j.logger.WithContext(ctx).WithError(err).Warn("memorial reminder run stopped")
				return stats, err
			}
			attempts++
			stats.Claimed++
			stats.Failed++
			failedIDs = append(failedIDs, outcome.MemorialID)
			j.logger.WithContext(ctx).WithError(err).Warn("memorial reminder entry failed",
				"memorial_id", outcome.MemorialID)
			continue
		}
		if outcome.Result == domain.DueNone {
			break
		}
		attempts++
		stats.Claimed++

		switch outcome.Result {
		case domain.DueSent:
			stats.Sent++
			// J-7: push after the row's transaction committed. A failure only
			// logs; the inbox row and the rolled plan stay.
			if outcome.NotificationID > 0 && j.dispatcher != nil {
				if err := j.dispatcher.Dispatch(ctx, outcome.NotificationID); err != nil {
					j.logger.WithContext(ctx).WithError(err).Warn("memorial reminder push failed",
						"notification_id", outcome.NotificationID, "memorial_id", outcome.MemorialID,
						"result", "failed", "error_code", push.ErrorCode(err))
				}
			}
		case domain.DueAlreadySent:
			stats.AlreadySent++
		case domain.DueSkippedLate:
			stats.SkippedLate++
		case domain.DueFailed:
			stats.Failed++
			failedIDs = append(failedIDs, outcome.MemorialID)
		}
		if attempts >= j.cfg.Reminder.MaxPerRun {
			stoppedAtMax = true
		}
	}

	if n, err := j.store.OverdueCount(ctx, now.Add(-time.Hour)); err != nil {
		j.logger.WithContext(ctx).WithError(err).Warn("memorial reminder overdue count failed")
	} else {
		stats.Overdue1h = n
	}
	if stoppedAtMax {
		j.logger.WithContext(ctx).Warn("memorial reminder run hit max_per_run; more entries wait for the next run",
			"max_per_run", j.cfg.Reminder.MaxPerRun)
	}
	// No name, note, title or body in the log (AC33).
	j.logger.WithContext(ctx).Info("memorial reminder run finished",
		"planned", stats.Planned, "claimed", stats.Claimed, "sent", stats.Sent,
		"skipped_late", stats.SkippedLate, "already_sent", stats.AlreadySent,
		"failed", stats.Failed, "overdue_1h", stats.Overdue1h)
	return stats, nil
}

// decide is the pure J-4 step: deliver-or-skip plus the rolled-forward plan.
func (j *MemorialReminderJob) decide(due domain.DueReminder, now time.Time) (domain.DueDecision, error) {
	m := &due.Memorial
	if m.Plan == nil {
		return domain.DueDecision{}, errors.New("due memorial has no plan")
	}
	deliver := domain.ShouldDeliver(*m.Plan, due.Location, now)

	var notice *domain.MemorialReminderNotice
	if deliver {
		days := domain.DaysLeft(*m.Plan, due.Location, now)
		relationship := relationshipLabel(m.Relationship)
		notice = &domain.MemorialReminderNotice{
			UserID: m.UserID, MemorialID: m.ID,
			Title: "Sổ giỗ", Body: reminderBody(days, relationship),
			AnniversaryDate: m.Plan.AnniversaryDate,
			Relationship:    m.Relationship, DaysLeft: days,
			IdempotencyKey: fmt.Sprintf("memorial:%d:%s", m.ID, m.Plan.AnniversaryDate.Format(time.DateOnly)),
		}
	}

	next, err := domain.PlanReminder(m, due.Location, now, m.Plan.AnniversaryDate.AddDate(0, 0, 1))
	if err != nil {
		return domain.DueDecision{}, fmt.Errorf("plan next anniversary: %w", err)
	}
	return domain.DueDecision{Deliver: deliver, Notice: notice, Next: &next}, nil
}

// relationshipLabel is the lower-case Vietnamese relationship used in the push
// copy. OTHER is "người thân"; the relative's name never appears.
func relationshipLabel(r domain.Relationship) string {
	switch r {
	case domain.RelationshipGrandfatherPaternal:
		return "ông nội"
	case domain.RelationshipGrandfatherMaternal:
		return "ông ngoại"
	case domain.RelationshipGrandmotherPaternal:
		return "bà nội"
	case domain.RelationshipGrandmotherMaternal:
		return "bà ngoại"
	case domain.RelationshipFather:
		return "cha"
	case domain.RelationshipMother:
		return "mẹ"
	case domain.RelationshipSpouse:
		return "vợ/chồng"
	case domain.RelationshipSibling:
		return "anh chị em"
	case domain.RelationshipChild:
		return "con"
	default:
		return "người thân"
	}
}

// reminderBody is product §3.1.1 chosen by the days left at send time.
func reminderBody(daysLeft int, relationship string) string {
	switch daysLeft {
	case 0:
		return fmt.Sprintf("Hôm nay là giỗ %s", relationship)
	case 1:
		return fmt.Sprintf("Ngày mai là giỗ %s", relationship)
	default:
		return fmt.Sprintf("Còn %d ngày nữa là giỗ %s", daysLeft, relationship)
	}
}
