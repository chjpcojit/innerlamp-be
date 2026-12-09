package domain

import (
	"errors"
	"fmt"
	"time"

	"chjpcoj.com.innerlamp/services/appService/domain/lunarcal"
)

// ErrInvalidAnniversary — a memorial has no usable day and month, or no
// reminder to plan. It can only come from a row the write path would have
// rejected, so callers treat it as a bug, not user input.
var ErrInvalidAnniversary = errors.New("invalid memorial anniversary")

// AnniversaryKey identifies the anniversary of a memorial in the calendar it
// was entered in. The day/month are always the regular (non-leap) lunar month:
// a person who died in a leap month is remembered in the regular month with the
// same number, every year (BR-MEM-05).
type AnniversaryKey struct {
	Calendar DeathCalendar
	Day      int
	Month    int
}

// AnniversaryKey returns the anniversary key of m.
//
// When the year of death is known the solar death date is the source: a lunar
// entry is converted with lunarcal and its leap flag dropped (BR-MEM-05). When
// the year is unknown the stored day/month are already in DeathCalendar.
func (m *Memorial) AnniversaryKey() (AnniversaryKey, error) {
	if m == nil {
		return AnniversaryKey{}, ErrInvalidAnniversary
	}
	if m.DeathDate != nil {
		if m.DeathCalendar == DeathCalendarLunar {
			l := lunarcal.SolarToLunar(*m.DeathDate)
			return AnniversaryKey{Calendar: DeathCalendarLunar, Day: l.Day, Month: l.Month}, nil
		}
		return AnniversaryKey{
			Calendar: DeathCalendarSolar,
			Day:      m.DeathDate.Day(),
			Month:    int(m.DeathDate.Month()),
		}, nil
	}
	if m.DeathDay == nil || m.DeathMonth == nil {
		return AnniversaryKey{}, ErrInvalidAnniversary
	}
	return AnniversaryKey{Calendar: m.DeathCalendar, Day: *m.DeathDay, Month: *m.DeathMonth}, nil
}

// NextAnniversary returns the first anniversary on or after fromDate, as a UTC
// midnight solar date. Day 30 in a 29-day lunar month falls on day 29
// (BR-MEM-06); 29 February in a common year falls on 28 February (BR-MEM-07).
func NextAnniversary(key AnniversaryKey, fromDate time.Time) (time.Time, error) {
	from := dateOnly(fromDate)
	if key.Month < 1 || key.Month > 12 || key.Day < 1 || key.Day > 31 {
		return time.Time{}, fmt.Errorf("%w: day %d month %d", ErrInvalidAnniversary, key.Day, key.Month)
	}

	switch key.Calendar {
	case DeathCalendarSolar:
		for year := from.Year(); year <= from.Year()+2; year++ {
			c := solarAnniversary(year, key.Month, key.Day)
			if !c.Before(from) {
				return c, nil
			}
		}
		return time.Time{}, fmt.Errorf("%w: no solar anniversary after %s", ErrInvalidAnniversary, from.Format(time.DateOnly))

	case DeathCalendarLunar:
		start := lunarcal.SolarToLunar(from).Year
		for year := start; year <= start+2; year++ {
			days, err := lunarcal.DaysInLunarMonth(year, key.Month, false)
			if err != nil {
				return time.Time{}, fmt.Errorf("lunar month %d/%d: %w", key.Month, year, err)
			}
			day := key.Day
			if day > days {
				day = days // BR-MEM-06
			}
			solar, err := lunarcal.LunarToSolar(lunarcal.Date{Day: day, Month: key.Month, Year: year})
			if err != nil {
				return time.Time{}, fmt.Errorf("lunar %d/%d/%d: %w", day, key.Month, year, err)
			}
			if !solar.Before(from) {
				return solar, nil
			}
		}
		return time.Time{}, fmt.Errorf("%w: no lunar anniversary after %s", ErrInvalidAnniversary, from.Format(time.DateOnly))

	default:
		return time.Time{}, fmt.Errorf("%w: calendar %q", ErrInvalidAnniversary, key.Calendar)
	}
}

// ReminderPlan is the stored reminder plan: the UTC instant the reminder is due
// and the solar anniversary date it belongs to.
type ReminderPlan struct {
	// At is the reminder instant in UTC.
	At time.Time
	// AnniversaryDate is the solar date of the anniversary, at UTC midnight.
	AnniversaryDate time.Time
}

// PlanReminder computes the reminder for m in loc: the first anniversary on or
// after both today in loc and notBefore whose reminder moment (anniversary minus
// the lead, at Reminder.Time, in loc) is not before now. A moment that has
// already passed is skipped and the following anniversary is planned
// (BR-MEM-11). Pass notBefore = the anniversary just sent + 1 day to roll the
// plan forward.
func PlanReminder(m *Memorial, loc *time.Location, now time.Time, notBefore time.Time) (ReminderPlan, error) {
	if m == nil || m.Reminder == nil {
		return ReminderPlan{}, fmt.Errorf("%w: no reminder", ErrInvalidAnniversary)
	}
	if loc == nil {
		return ReminderPlan{}, fmt.Errorf("%w: no time zone", ErrInvalidAnniversary)
	}
	key, err := m.AnniversaryKey()
	if err != nil {
		return ReminderPlan{}, err
	}
	hh, mm, err := parseClock(m.Reminder.Time)
	if err != nil {
		return ReminderPlan{}, err
	}

	from := dateOnly(now.In(loc))
	if nb := dateOnly(notBefore); nb.After(from) {
		from = nb
	}
	lead := m.Reminder.DaysBefore

	// One year is enough for the "moment already passed" case, the second
	// covers notBefore landing on the anniversary itself. The bound is only a
	// guard against a plan that never lands in the future.
	for i := 0; i < 3; i++ {
		anniversary, err := NextAnniversary(key, from)
		if err != nil {
			return ReminderPlan{}, err
		}
		y, mo, d := anniversary.Date()
		moment := time.Date(y, mo, d-lead, hh, mm, 0, 0, loc)
		if !moment.Before(now) {
			return ReminderPlan{At: moment.UTC(), AnniversaryDate: anniversary}, nil
		}
		from = anniversary.AddDate(0, 0, 1)
	}
	return ReminderPlan{}, fmt.Errorf("%w: no reminder moment after %s", ErrInvalidAnniversary, now.Format(time.RFC3339))
}

// ShouldDeliver reports whether a due plan is still worth delivering: a late
// reminder is sent as long as the anniversary day has not ended in loc
// (BR-MEM-13).
func ShouldDeliver(plan ReminderPlan, loc *time.Location, now time.Time) bool {
	if loc == nil {
		return false
	}
	y, m, d := plan.AnniversaryDate.Date()
	endOfDay := time.Date(y, m, d+1, 0, 0, 0, 0, loc)
	return now.Before(endOfDay)
}

// DaysLeft is the whole number of days from today in loc to the planned
// anniversary (BR-MEM-08).
func DaysLeft(plan ReminderPlan, loc *time.Location, now time.Time) int {
	if loc == nil {
		return 0
	}
	today := dateOnly(now.In(loc))
	return int(plan.AnniversaryDate.Sub(today).Hours() / 24)
}

// solarAnniversary is the solar date of day/month in year, with the 29 February
// fallback of BR-MEM-07.
func solarAnniversary(year, month, day int) time.Time {
	if month == 2 && day == 29 && !isLeapYear(year) {
		day = 28
	}
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

func isLeapYear(year int) bool {
	return year%4 == 0 && (year%100 != 0 || year%400 == 0)
}

// dateOnly truncates t to its calendar date at UTC midnight. Calendar dates are
// compared in UTC so the comparison is independent of the zone they came from.
func dateOnly(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// parseClock reads "HH:mm".
func parseClock(s string) (hour, minute int, err error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: time %q", ErrInvalidAnniversary, s)
	}
	return t.Hour(), t.Minute(), nil
}
