package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"chjpcoj.com.innerlamp/services/appService/config"
	"chjpcoj.com.innerlamp/services/appService/domain"
)

type fakeReminderStore struct {
	planCounts []int
	planErr    error
	outcomes   []domain.DueOutcome
	errs       []error
	next       int
	overdue    int
}

func (f *fakeReminderStore) PlanUnplanned(context.Context, int, []int64, domain.PlanFunc) (int, []int64, error) {
	if f.planErr != nil {
		return 0, nil, f.planErr
	}
	if len(f.planCounts) == 0 {
		return 0, nil, nil
	}
	n := f.planCounts[0]
	f.planCounts = f.planCounts[1:]
	return n, nil, nil
}

func (f *fakeReminderStore) ProcessNextDue(context.Context, time.Time, []int64, domain.DueHandler) (domain.DueOutcome, error) {
	if f.next >= len(f.outcomes) {
		return domain.DueOutcome{Result: domain.DueNone}, nil
	}
	o := f.outcomes[f.next]
	var err error
	if f.next < len(f.errs) {
		err = f.errs[f.next]
	}
	f.next++
	return o, err
}

func (f *fakeReminderStore) OverdueCount(context.Context, time.Time) (int, error) {
	return f.overdue, nil
}

type fakeDispatcher struct {
	ids  []int64
	fail bool
}

func (f *fakeDispatcher) Dispatch(_ context.Context, id int64) error {
	f.ids = append(f.ids, id)
	if f.fail {
		return errors.New("push failed")
	}
	return nil
}

func reminderJobConfig() config.MemorialConfig {
	return config.MemorialConfig{Reminder: config.MemorialReminderConfig{PlanBatch: 2, MaxPerRun: 100}}
}

func TestMemorialReminderJob_RunCountsAndDispatches(t *testing.T) {
	store := &fakeReminderStore{
		planCounts: []int{2, 0},
		outcomes: []domain.DueOutcome{
			{Result: domain.DueSent, MemorialID: 1, NotificationID: 10},
			{Result: domain.DueAlreadySent, MemorialID: 2, NotificationID: 11},
			{Result: domain.DueSkippedLate, MemorialID: 3},
			{Result: domain.DueFailed, MemorialID: 4},
			{Result: domain.DueSent, MemorialID: 5, NotificationID: 12},
			{Result: domain.DueNone},
		},
		errs:    []error{nil, nil, nil, errors.New("boom"), nil, nil},
		overdue: 2,
	}
	dispatcher := &fakeDispatcher{}
	job := NewMemorialReminderJob(store, dispatcher, reminderJobConfig(), newLogger())

	stats, err := job.Run(context.Background(), time.Now())
	require.NoError(t, err)
	assert.Equal(t, 2, stats.Planned)
	assert.Equal(t, 5, stats.Claimed, "a failed attempt counts toward max_per_run")
	assert.Equal(t, 2, stats.Sent)
	assert.Equal(t, 1, stats.AlreadySent)
	assert.Equal(t, 1, stats.SkippedLate)
	assert.Equal(t, 1, stats.Failed)
	assert.Equal(t, 2, stats.Overdue1h)
	assert.Equal(t, []int64{10, 12}, dispatcher.ids, "push only for newly created rows")
}

func TestMemorialReminderJob_MaxPerRunStopsThePass(t *testing.T) {
	store := &fakeReminderStore{
		outcomes: []domain.DueOutcome{
			{Result: domain.DueSent, MemorialID: 1, NotificationID: 1},
			{Result: domain.DueSent, MemorialID: 2, NotificationID: 2},
			{Result: domain.DueSent, MemorialID: 3, NotificationID: 3},
		},
	}
	cfg := reminderJobConfig()
	cfg.Reminder.MaxPerRun = 2
	job := NewMemorialReminderJob(store, &fakeDispatcher{}, cfg, newLogger())

	stats, err := job.Run(context.Background(), time.Now())
	require.NoError(t, err)
	assert.Equal(t, 2, stats.Claimed)
	assert.Equal(t, 2, stats.Sent)
}

func TestMemorialReminderJob_PushFailureDoesNotChangeStats(t *testing.T) {
	store := &fakeReminderStore{outcomes: []domain.DueOutcome{{Result: domain.DueSent, MemorialID: 1, NotificationID: 9}}}
	dispatcher := &fakeDispatcher{fail: true}
	job := NewMemorialReminderJob(store, dispatcher, reminderJobConfig(), newLogger())

	stats, err := job.Run(context.Background(), time.Now())
	require.NoError(t, err, "a push failure is logged, not returned")
	assert.Equal(t, 1, stats.Sent)
	assert.Equal(t, []int64{9}, dispatcher.ids)
}

func TestMemorialReminderJob_DecideDeliversLateInTheDay(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	require.NoError(t, err)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, loc)
	anniversary := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC) // today
	plan := &domain.ReminderPlan{At: time.Date(2026, 12, 8, 7, 0, 0, 0, loc), AnniversaryDate: anniversary}
	died := time.Date(2015, 12, 9, 0, 0, 0, 0, time.UTC)
	m := domain.Memorial{ID: 7, UserID: 1, Relationship: domain.RelationshipMother,
		DeathCalendar: domain.DeathCalendarSolar, DeathDate: &died,
		Reminder: &domain.Reminder{DaysBefore: 1, Time: "07:00"}, Plan: plan}
	job := NewMemorialReminderJob(&fakeReminderStore{}, &fakeDispatcher{}, reminderJobConfig(), newLogger())

	decision, err := job.decide(domain.DueReminder{Memorial: m, Location: loc}, now)
	require.NoError(t, err)
	assert.True(t, decision.Deliver, "a late reminder is still sent on the anniversary day")
	require.NotNil(t, decision.Notice)
	assert.Equal(t, "Hôm nay là giỗ mẹ", decision.Notice.Body, "days left is computed at send time")
	assert.Equal(t, "memorial:7:2026-12-09", decision.Notice.IdempotencyKey)
	assert.Equal(t, now.Year()+1, decision.Next.AnniversaryDate.Year())

	// After the anniversary day ends, the row is skipped and the plan still rolls.
	late := time.Date(2026, 12, 10, 0, 30, 0, 0, loc)
	decision, err = job.decide(domain.DueReminder{Memorial: m, Location: loc}, late)
	require.NoError(t, err)
	assert.False(t, decision.Deliver)
	assert.Nil(t, decision.Notice)
	require.NotNil(t, decision.Next)
}

func TestReminderBodyCopy(t *testing.T) {
	assert.Equal(t, "Hôm nay là giỗ cha", reminderBody(0, "cha"))
	assert.Equal(t, "Ngày mai là giỗ cha", reminderBody(1, "cha"))
	assert.Equal(t, "Còn 3 ngày nữa là giỗ người thân", reminderBody(3, "người thân"))
	assert.Equal(t, "người thân", relationshipLabel(domain.RelationshipOther))
	assert.Equal(t, "ông nội", relationshipLabel(domain.RelationshipGrandfatherPaternal))
	assert.Equal(t, "vợ/chồng", relationshipLabel(domain.RelationshipSpouse))
}
