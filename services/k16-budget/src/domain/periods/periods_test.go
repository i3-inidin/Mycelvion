package periods_test

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
)

const (
	berlin = "Europe/Berlin"
	// In Beirut the clock is changed at midnight, on Lord Howe Island by half an hour.
	beirut = "Asia/Beirut"
	howe   = "Australia/Lord_Howe"
)

// at reads a moment in UTC.
func at(t *testing.T, text string) time.Time {
	t.Helper()
	moment, err := time.Parse("2006-01-02 15:04", text)
	if err != nil {
		t.Fatal(err)
	}
	return moment
}

// calendar returns the calendar of a zone.
func calendar(t *testing.T, zone string) periods.Calendar {
	t.Helper()
	found, err := periods.In(zone)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// Periods follow the clock of the zone, also over midnight, the end of a month and a clock change.
func TestPeriodsFollowTheClock(t *testing.T) {
	for name, test := range map[string]struct {
		zone               string
		length             periods.Length
		moment, start, end string
	}{
		"end of a day":            {berlin, periods.Day, "2026-01-31 22:59", "2026-01-30 23:00", "2026-01-31 23:00"},
		"begin of a day":          {berlin, periods.Day, "2026-01-31 23:00", "2026-01-31 23:00", "2026-02-01 23:00"},
		"end of a month":          {berlin, periods.Month, "2026-01-31 22:59", "2025-12-31 23:00", "2026-01-31 23:00"},
		"begin of a month":        {berlin, periods.Month, "2026-01-31 23:00", "2026-01-31 23:00", "2026-02-28 23:00"},
		"month with a change":     {berlin, periods.Month, "2026-03-10 12:00", "2026-02-28 23:00", "2026-03-31 22:00"},
		"week from Monday":        {berlin, periods.Week, "2026-01-01 12:00", "2025-12-28 23:00", "2026-01-04 23:00"},
		"Sunday ends a week":      {berlin, periods.Week, "2026-01-04 22:00", "2025-12-28 23:00", "2026-01-04 23:00"},
		"day of 23 hours":         {berlin, periods.Day, "2026-03-29 12:00", "2026-03-28 23:00", "2026-03-29 22:00"},
		"day of 25 hours":         {berlin, periods.Day, "2026-10-25 00:30", "2026-10-24 22:00", "2026-10-25 23:00"},
		"hour before it repeats":  {berlin, periods.Hour, "2026-10-25 00:30", "2026-10-25 00:00", "2026-10-25 01:00"},
		"hour that repeats":       {berlin, periods.Hour, "2026-10-25 01:30", "2026-10-25 01:00", "2026-10-25 02:00"},
		"day without a midnight":  {beirut, periods.Day, "2026-03-29 10:00", "2026-03-28 22:00", "2026-03-29 21:00"},
		"day before it":           {beirut, periods.Day, "2026-03-28 21:59", "2026-03-27 22:00", "2026-03-28 22:00"},
		"day with 23:00 twice":    {beirut, periods.Day, "2026-10-24 21:30", "2026-10-23 21:00", "2026-10-24 22:00"},
		"half hour that repeats":  {howe, periods.Hour, "2026-04-04 15:10", "2026-04-04 15:00", "2026-04-04 15:30"},
		"zone without any change": {"UTC", periods.Day, "2026-03-29 12:00", "2026-03-29 00:00", "2026-03-30 00:00"},
	} {
		t.Run(name, func(t *testing.T) {
			found := calendar(t, test.zone).At(test.length, at(t, test.moment))
			if !found.Start.Equal(at(t, test.start)) || !found.End.Equal(at(t, test.end)) {
				t.Errorf("from %s until %s", found.Start, found.End)
			}
		})
	}
}

// Every moment lies in exactly one period: the next one begins where one ends.
func TestPeriodsHaveNoGaps(t *testing.T) {
	for _, zone := range []string{"Europe/Tallinn", beirut, howe, "America/New_York"} {
		for _, length := range []periods.Length{periods.Hour, periods.Day, periods.Week, periods.Month} {
			days := calendar(t, zone)
			last := days.At(length, at(t, "2026-01-01 12:00"))
			for last.End.Before(at(t, "2027-01-01 12:00")) {
				next := days.At(length, last.End)
				before := days.At(length, last.End.Add(-time.Nanosecond))
				if !next.Start.Equal(last.End) || before != last || !next.End.After(next.Start) {
					t.Fatalf("%s, %s: %v is followed by %v", zone, length, last, next)
				}
				last = next
			}
		}
	}
}

// A span is cut where periods begin, and has a part of the first and of the last one.
func TestDividing(t *testing.T) {
	days := calendar(t, berlin)
	span := days.Days(at(t, "2026-03-28 12:00"), at(t, "2026-04-01 22:00"))
	if !span.Start.Equal(at(t, "2026-03-27 23:00")) || !span.End.Equal(at(t, "2026-04-01 22:00")) {
		t.Errorf("the days: %v", span)
	}
	months := days.Divide(span, periods.Month)
	if len(months) != 2 || months[0].Start != span.Start || !months[0].End.Equal(at(t, "2026-03-31 22:00")) ||
		months[1].Start != months[0].End || months[1].End != span.End {
		t.Errorf("the months: %v", months)
	}
	var names []string
	for _, day := range days.Divide(span, periods.Day) {
		names = append(names, days.Date(day.Start))
	}
	if !slices.Equal(names, []string{"2026-03-28", "2026-03-29", "2026-03-30", "2026-03-31", "2026-04-01"}) {
		t.Errorf("the days: %q", names)
	}
}

// Going back some months never leads to an earlier day than it did the day before.
func TestGoingBackMonths(t *testing.T) {
	days := calendar(t, berlin)
	for moment, wanted := range map[string]string{
		"2026-03-31 12:00": "2025-02-28", "2026-04-01 12:00": "2025-03-01", "2026-01-15 23:30": "2024-12-16",
	} {
		if found := days.Date(days.Back(at(t, moment), 13, 0)); found != wanted {
			t.Errorf("13 months before %s is %s instead of %s", moment, found, wanted)
		}
	}
	last := days.Back(at(t, "2026-01-01 12:00"), 13, 0)
	for day := at(t, "2026-01-02 12:00"); day.Year() < 2030; day = day.AddDate(0, 0, 1) {
		next := days.Back(day, 13, 0)
		if next.Before(last) {
			t.Fatalf("on %s it is %s after %s", day, next, last)
		}
		last = next
	}
}

// Days are those of the calendar: the one in which the clock is set forward has 23 hours and counts.
func TestGoingBackDays(t *testing.T) {
	days := calendar(t, berlin)
	for moment, wanted := range map[string]string{
		"2026-04-02 22:10": "2026-03-26 23:00", "2026-01-03 12:00": "2025-12-26 23:00",
	} {
		if found := days.Back(at(t, moment), 0, 7); !found.Equal(at(t, wanted)) {
			t.Errorf("7 days before %s is %s instead of %s", moment, found, wanted)
		}
	}
}

func TestUnknownZone(t *testing.T) {
	if _, err := periods.In("Europe/Atlantis"); err == nil {
		t.Error("a zone that does not exist has a calendar")
	}
}
