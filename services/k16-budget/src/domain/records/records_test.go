package records_test

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/records"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reports"
)

// calendar is that of Tallinn, where the clock is set forward on 29 March 2026.
func calendar(t *testing.T) periods.Calendar {
	t.Helper()
	found, err := periods.In("Europe/Tallinn")
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// at reads a moment in UTC.
func at(t *testing.T, text string) time.Time {
	t.Helper()
	moment, err := time.Parse("2006-01-02 15:04", text)
	if err != nil {
		t.Fatal(err)
	}
	return moment
}

// The limits move at one in the morning of the installation, and only then.
func TestTheLimitsMoveOnceADay(t *testing.T) {
	for moment, wanted := range map[string][3]string{
		"2026-03-31 21:59": {"2025-02-27 22:00", "2026-03-23 22:00", "2026-03-22 22:00"},
		"2026-03-31 22:00": {"2025-02-28 22:00", "2026-03-24 22:00", "2026-03-23 22:00"},
		"2026-04-01 21:59": {"2025-02-28 22:00", "2026-03-24 22:00", "2026-03-23 22:00"},
		"2026-04-06 22:00": {"2025-03-06 22:00", "2026-03-30 21:00", "2026-03-29 21:00"},
	} {
		limits := records.LimitsAt(calendar(t), at(t, moment))
		for index, found := range []time.Time{limits.Usage, limits.Reservations, limits.Counters} {
			if !found.Equal(at(t, wanted[index])) {
				t.Errorf("%s, limit %d: %s instead of %s", moment, index, found.UTC(), wanted[index])
			}
		}
	}
}

// What a report may begin with is there until the report is done, and a counter lives longer than
// every reservation that can still change it.
func TestNothingGoesTooEarly(t *testing.T) {
	rules := reports.Rules{Calendar: calendar(t)}
	for moment, end := at(t, "2026-01-01 00:20"), at(t, "2028-03-01 00:00"); moment.Before(end); {
		limits := records.LimitsAt(rules.Calendar, moment.Add(time.Minute))
		if since := rules.Since(moment); limits.Usage.After(since) {
			t.Fatalf("%s: usage since %s is gone at %s", moment, since, limits.Usage)
		}
		if limits.Reservations.Sub(limits.Counters) < 23*time.Hour {
			t.Fatalf("%s: a counter goes with its reservations", moment)
		}
		moment = moment.Add(7 * time.Hour)
	}
}
