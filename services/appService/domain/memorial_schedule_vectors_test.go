package domain

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The product spec owns these vectors; the tests read them from the repo rather
// than copying them (AC46, NFR-MEM-03). A wrong expectation is fixed by
// regenerating the JSON via ba-writer, never by editing the numbers here.
const (
	nextAnniversaryVectorFile = "next-anniversary.json"
	reminderMomentVectorFile  = "reminder-moment.json"
)

func findMemorialRule(t *testing.T, name string) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		p := filepath.Join(dir, "docs", "product", "memorial", "rules", name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("vector file %q not found above %s", name, dir)
		}
		dir = parent
	}
}

func readVectors(t *testing.T, name string, dst any) {
	t.Helper()
	path := findMemorialRule(t, name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
}

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatalf("bad date %q: %v", s, err)
	}
	return d
}

func memorialForVector(calendar string, day, month int) *Memorial {
	d, mo := day, month
	return &Memorial{
		FullName:      "vector",
		Relationship:  RelationshipFather,
		DeathCalendar: DeathCalendar(calendar),
		DeathDay:      &d,
		DeathMonth:    &mo,
	}
}

type nextAnniversaryVector struct {
	Cases []struct {
		Name  string `json:"name"`
		Input struct {
			Today    string `json:"today"`
			Calendar string `json:"calendar"`
			Day      int    `json:"day"`
			Month    int    `json:"month"`
		} `json:"input"`
		Expected struct {
			NextDate string `json:"next_date"`
		} `json:"expected"`
	} `json:"cases"`
}

func TestNextAnniversaryVectors(t *testing.T) {
	var v nextAnniversaryVector
	readVectors(t, nextAnniversaryVectorFile, &v)
	if len(v.Cases) == 0 {
		t.Fatal("next-anniversary.json has no cases")
	}
	for _, c := range v.Cases {
		m := memorialForVector(c.Input.Calendar, c.Input.Day, c.Input.Month)
		key, err := m.AnniversaryKey()
		if err != nil {
			t.Errorf("%s: AnniversaryKey: %v", c.Name, err)
			continue
		}
		got, err := NextAnniversary(key, mustDate(t, c.Input.Today))
		if err != nil {
			t.Errorf("%s: NextAnniversary: %v", c.Name, err)
			continue
		}
		if got.Format("2006-01-02") != c.Expected.NextDate {
			t.Errorf("%s: next = %s, want %s", c.Name, got.Format("2006-01-02"), c.Expected.NextDate)
		}
	}
}

type reminderMomentVectors struct {
	Cases []struct {
		Name  string `json:"name"`
		Input struct {
			Calendar string `json:"calendar"`
			Day      int    `json:"day"`
			Month    int    `json:"month"`
			Now      string `json:"now"`
			TimeZone string `json:"time_zone"`
			LeadDays int    `json:"lead_days"`
			Time     string `json:"time"`
		} `json:"input"`
		Expected struct {
			AnniversaryDate string `json:"anniversary_date"`
			ReminderAt      string `json:"reminder_at"`
		} `json:"expected"`
	} `json:"cases"`
	DeliveryCases []struct {
		Name  string `json:"name"`
		Input struct {
			TimeZone        string `json:"time_zone"`
			AnniversaryDate string `json:"anniversary_date"`
			ReminderAt      string `json:"reminder_at"`
			Now             string `json:"now"`
		} `json:"input"`
		Expected struct {
			Deliver bool `json:"deliver"`
		} `json:"expected"`
	} `json:"delivery_cases"`
}

func TestReminderMomentVectors(t *testing.T) {
	var v reminderMomentVectors
	readVectors(t, reminderMomentVectorFile, &v)
	if len(v.Cases) == 0 || len(v.DeliveryCases) == 0 {
		t.Fatal("reminder-moment.json has no cases or delivery_cases")
	}

	for _, c := range v.Cases {
		now, err := time.Parse(time.RFC3339, c.Input.Now)
		if err != nil {
			t.Errorf("%s: bad now %q: %v", c.Name, c.Input.Now, err)
			continue
		}
		loc, err := time.LoadLocation(c.Input.TimeZone)
		if err != nil {
			t.Errorf("%s: load %q: %v", c.Name, c.Input.TimeZone, err)
			continue
		}
		m := memorialForVector(c.Input.Calendar, c.Input.Day, c.Input.Month)
		m.Reminder = &Reminder{DaysBefore: c.Input.LeadDays, Time: c.Input.Time}

		plan, err := PlanReminder(m, loc, now, now)
		if err != nil {
			t.Errorf("%s: PlanReminder: %v", c.Name, err)
			continue
		}
		if got := plan.AnniversaryDate.Format("2006-01-02"); got != c.Expected.AnniversaryDate {
			t.Errorf("%s: anniversary = %s, want %s", c.Name, got, c.Expected.AnniversaryDate)
		}
		want, err := time.Parse(time.RFC3339, c.Expected.ReminderAt)
		if err != nil {
			t.Errorf("%s: bad expected reminder_at %q: %v", c.Name, c.Expected.ReminderAt, err)
			continue
		}
		if !plan.At.Equal(want) {
			t.Errorf("%s: reminder_at = %s, want %s (instant)", c.Name, plan.At.Format(time.RFC3339), want.Format(time.RFC3339))
		}
	}

	for _, c := range v.DeliveryCases {
		loc, err := time.LoadLocation(c.Input.TimeZone)
		if err != nil {
			t.Errorf("%s: load %q: %v", c.Name, c.Input.TimeZone, err)
			continue
		}
		now, err := time.Parse(time.RFC3339, c.Input.Now)
		if err != nil {
			t.Errorf("%s: bad now: %v", c.Name, err)
			continue
		}
		at, err := time.Parse(time.RFC3339, c.Input.ReminderAt)
		if err != nil {
			t.Errorf("%s: bad reminder_at: %v", c.Name, err)
			continue
		}
		plan := ReminderPlan{At: at, AnniversaryDate: mustDate(t, c.Input.AnniversaryDate)}
		if got := ShouldDeliver(plan, loc, now); got != c.Expected.Deliver {
			t.Errorf("%s: ShouldDeliver = %v, want %v", c.Name, got, c.Expected.Deliver)
		}
	}
}

// TestPlanReminder_LegacySettingsKeepsWorking — a row written before v4.0 may
// hold 14 days / 07:30 (AC17a). Planning must accept it; only new writes are
// restricted to the 0/1/3/7 and 06/07/12/19 choices.
func TestPlanReminder_LegacySettingsKeepsWorking(t *testing.T) {
	m := memorialForVector("lunar", 15, 10)
	m.Reminder = &Reminder{DaysBefore: 14, Time: "07:30"}
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 14, 9, 0, 0, 0, loc)

	plan, err := PlanReminder(m, loc, now, now)
	if err != nil {
		t.Fatalf("PlanReminder: %v", err)
	}
	if got := plan.AnniversaryDate.Format("2006-01-02"); got != "2026-11-23" {
		t.Errorf("anniversary = %s, want 2026-11-23", got)
	}
	want := time.Date(2026, 11, 9, 7, 30, 0, 0, loc) // 14 days before 23/11 at 07:30
	if !plan.At.Equal(want) {
		t.Errorf("reminder_at = %s, want %s", plan.At, want)
	}
}

// TestPlanReminder_NowEqualToMoment — the moment equal to now is not "already
// passed": the anniversary is still planned (BR-MEM-11).
func TestPlanReminder_NowEqualToMoment(t *testing.T) {
	m := memorialForVector("solar", 20, 11)
	m.Reminder = &Reminder{DaysBefore: 1, Time: "07:00"}
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 19, 7, 0, 0, 0, loc)

	plan, err := PlanReminder(m, loc, now, now)
	if err != nil {
		t.Fatalf("PlanReminder: %v", err)
	}
	if got := plan.AnniversaryDate.Format("2006-01-02"); got != "2026-11-20" {
		t.Errorf("anniversary = %s, want 2026-11-20", got)
	}
	if !plan.At.Equal(now) {
		t.Errorf("reminder_at = %s, want %s", plan.At, now)
	}
}

// TestPlanReminder_NotBeforeRollsForward — after a reminder was sent, the job
// asks for the plan after that anniversary's day (Step J-4).
func TestPlanReminder_NotBeforeRollsForward(t *testing.T) {
	m := memorialForVector("lunar", 15, 10)
	m.Reminder = &Reminder{DaysBefore: 1, Time: "07:00"}
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 23, 10, 0, 0, 0, loc)
	notBefore := time.Date(2026, 11, 24, 0, 0, 0, 0, loc)

	plan, err := PlanReminder(m, loc, now, notBefore)
	if err != nil {
		t.Fatalf("PlanReminder: %v", err)
	}
	if got := plan.AnniversaryDate.Format("2006-01-02"); got != "2027-11-12" {
		t.Errorf("anniversary = %s, want 2027-11-12", got)
	}
}

// TestAnniversaryKey_LunarKnownYearInLeapMonth — a person who died in a leap
// lunar month is remembered in the regular month with the same number
// (BR-MEM-05); the solar death date is converted, never the leap flag reused.
func TestAnniversaryKey_LunarKnownYearInLeapMonth(t *testing.T) {
	died := time.Date(2025, 8, 3, 0, 0, 0, 0, time.UTC) // lunar 10/6 nhuận 2025
	m := &Memorial{
		FullName:      "leap",
		Relationship:  RelationshipFather,
		DeathCalendar: DeathCalendarLunar,
		DeathDate:     &died,
	}
	key, err := m.AnniversaryKey()
	if err != nil {
		t.Fatalf("AnniversaryKey: %v", err)
	}
	if want := (AnniversaryKey{Calendar: DeathCalendarLunar, Day: 10, Month: 6}); key != want {
		t.Errorf("key = %+v, want %+v", key, want)
	}

	m.Reminder = &Reminder{DaysBefore: 1, Time: "07:00"}
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2025, 8, 10, 9, 0, 0, 0, loc)
	plan, err := PlanReminder(m, loc, now, now)
	if err != nil {
		t.Fatalf("PlanReminder: %v", err)
	}
	if got := plan.AnniversaryDate.Format("2006-01-02"); got != "2026-07-23" {
		t.Errorf("anniversary = %s, want 2026-07-23", got)
	}
}

func TestDaysLeftAndDeliveryBoundary(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	plan := ReminderPlan{
		At:              time.Date(2026, 11, 22, 7, 0, 0, 0, loc),
		AnniversaryDate: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC),
	}
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, loc)
	if got := DaysLeft(plan, loc, now); got != 3 {
		t.Errorf("DaysLeft = %d, want 3", got)
	}
	// The anniversary day ends at 00:00 the next day in the account zone; exactly
	// midnight is already the next day, so the late reminder is skipped.
	if ShouldDeliver(plan, loc, time.Date(2026, 11, 24, 0, 0, 0, 0, loc)) {
		t.Error("ShouldDeliver at the end of the anniversary day = true, want false")
	}
	if !ShouldDeliver(plan, loc, time.Date(2026, 11, 23, 23, 59, 59, 0, loc)) {
		t.Error("ShouldDeliver just before the end of the anniversary day = false, want true")
	}
}
