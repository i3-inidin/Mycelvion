package periods_test

import (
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

func TestUnknownZone(t *testing.T) {
	if _, err := periods.In("Europe/Atlantis"); err == nil {
		t.Error("a zone that does not exist has a calendar")
	}
}
