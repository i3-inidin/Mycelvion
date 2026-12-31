// Tests of the times of a schedule, above all on the days when the clocks change.

package schedule_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/schedule"
)

const tallinn = "Europe/Tallinn"

// definition returns a schedule with the values that the contract has by itself.
func definition(cron, zone string, changes ...func(made *schedule.Definition)) schedule.Definition {
	made := schedule.Definition{
		Cron: cron, Zone: zone, Lead: wire.Duration(2 * time.Minute), Lateness: wire.Duration(time.Hour),
		Gap: schedule.NextValid, Overlap: schedule.First, CatchUp: schedule.Skip,
	}
	for _, change := range changes {
		change(&made)
	}
	return made
}

// open reads a definition, or ends the test.
func open(t *testing.T, from schedule.Definition) *schedule.Schedule {
	t.Helper()
	made, err := schedule.New(from)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// at reads a moment, given in UTC without seconds.
func at(t *testing.T, text string) time.Time {
	t.Helper()
	moment, err := time.Parse("2006-01-02 15:04", text)
	if err != nil {
		t.Fatal(err)
	}
	return moment
}

// write returns moments as at reads them.
func write(moments []time.Time) []string {
	texts := []string{}
	for _, moment := range moments {
		texts = append(texts, moment.UTC().Format("2006-01-02 15:04"))
	}
	return texts
}

func skipGap(made *schedule.Definition)   { made.Gap = schedule.SkipGap }
func both(made *schedule.Definition)      { made.Overlap = schedule.Both }
func latestOne(made *schedule.Definition) { made.CatchUp = schedule.LatestOne }

func TestTimesFollowTheClocksOfTheZone(t *testing.T) {
	// In Tallinn the clocks go from 03:00 to 04:00 on 29 March 2026, and from 04:00 to 03:00 on 25 October,
	// both at 01:00 UTC. On Lord Howe Island they go back by half an hour.
	for _, test := range []struct {
		name        string
		definition  schedule.Definition
		from, until string
		times       []string
	}{
		{"forward", definition("0 8 * * *", tallinn), "2026-03-28 00:00", "2026-03-30 00:00",
			[]string{"2026-03-28 06:00", "2026-03-29 05:00"}},
		{"back", definition("0 8 * * *", tallinn), "2026-10-24 00:00", "2026-10-26 00:00",
			[]string{"2026-10-24 05:00", "2026-10-25 06:00"}},
		{"a time that does not exist", definition("30 3 * * *", tallinn), "2026-03-28 12:00", "2026-03-30 12:00",
			[]string{"2026-03-29 01:00", "2026-03-30 00:30"}},
		{"left out", definition("30 3 * * *", tallinn, skipGap), "2026-03-28 12:00", "2026-03-30 12:00",
			[]string{"2026-03-30 00:30"}},
		{"several that become one", definition("*/5 3,4 29 3 *", tallinn), "2026-03-29 00:00", "2026-03-29 01:07",
			[]string{"2026-03-29 01:00", "2026-03-29 01:05"}},
		{"a time that exists twice", definition("30 3 * * *", tallinn), "2026-10-24 12:00", "2026-10-25 12:00",
			[]string{"2026-10-25 00:30"}},
		{"both of them", definition("30 3 * * *", tallinn, both), "2026-10-24 12:00", "2026-10-25 12:00",
			[]string{"2026-10-25 00:30", "2026-10-25 01:30"}},
		{"half an hour", definition("45 1 * * *", "Australia/Lord_Howe", both), "2026-04-04 00:00", "2026-04-05 00:00",
			[]string{"2026-04-04 14:45", "2026-04-04 15:15"}},
		{"a zone with half an hour", definition("0 9 * * 1-5", "Asia/Kolkata"), "2026-06-05 00:00",
			"2026-06-09 00:00", []string{"2026-06-05 03:30", "2026-06-08 03:30"}},
		{"after the first, up to the last", definition("0 * * * *", "UTC"), "2026-06-05 07:00", "2026-06-05 09:00",
			[]string{"2026-06-05 08:00", "2026-06-05 09:00"}},
	} {
		times := open(t, test.definition).Between(at(t, test.from), at(t, test.until))
		if got := write(times); !slices.Equal(got, test.times) {
			t.Errorf("%s: %q", test.name, got)
		}
	}
}

func TestDaysOfTheMonthAndOfTheWeek(t *testing.T) {
	// 1 June 2026 is a Monday.
	for cron, days := range map[string][]string{
		"0 9 10 6 1":      {"01", "08", "10", "15", "22", "29"},
		"0 9 10-12 6 *":   {"10", "11", "12"},
		"0 9 * 6 0":       {"07", "14", "21", "28"},
		"0 9 */10 6 0,1":  {"01", "21"},
		"0 9 1-31/15 6 *": {"01", "16"},
		"0 9 31 6 *":      nil,
	} {
		times := []string{}
		made, err := schedule.New(definition(cron, "UTC"))
		if err == nil {
			for _, each := range made.Between(at(t, "2026-06-01 00:00"), at(t, "2026-06-30 23:00")) {
				times = append(times, each.Format("02"))
			}
		}
		if !slices.Equal(times, days) || (len(days) == 0) != errors.Is(err, schedule.ErrInvalid) {
			t.Errorf("%s: %q, %v", cron, times, err)
		}
	}
}

func TestSomeSchedulesCannotBeUsed(t *testing.T) {
	for _, test := range []struct{ cron, zone string }{
		{"", "UTC"}, {"0 8 * *", "UTC"}, {"0 8 * * * *", "UTC"}, {"60 8 * * *", "UTC"}, {"0 24 * * *", "UTC"},
		{"0 8 0 * *", "UTC"}, {"0 8 * 13 *", "UTC"}, {"0 8 * * 7", "UTC"}, {"0 8 * * MON", "UTC"},
		{"0 8-6 * * *", "UTC"}, {"0/5 8 * * *", "UTC"}, {"*/0 8 * * *", "UTC"}, {"-5 8 * * *", "UTC"},
		{"0,, 8 * * *", "UTC"}, {"@daily", "UTC"},
		// Two times are closer than five minutes, the last ones over midnight.
		{"* * * * *", "UTC"}, {"0,3 8 * * *", "UTC"}, {"2,58 0,23 * * *", "UTC"},
		{"0 8 * * *", ""}, {"0 8 * * *", "Local"}, {"0 8 * * *", "Europe/Atlantis"},
		{"0 8 30 2 *", "UTC"},
	} {
		if _, err := schedule.New(definition(test.cron, test.zone)); !errors.Is(err, schedule.ErrInvalid) {
			t.Errorf("%q in %q: %v", test.cron, test.zone, err)
		}
	}
	if _, err := schedule.New(definition("*/5 * * * *", "UTC")); err != nil {
		t.Error(err)
	}
}

func TestTheNextTimeCanBeFarAway(t *testing.T) {
	made := open(t, definition("0 0 29 2 *", "UTC"))
	// 2100 is no leap year.
	next, found := made.Next(at(t, "2096-02-29 00:00"))
	if !found || !next.Equal(at(t, "2104-02-29 00:00")) {
		t.Errorf("%s, %v", next, found)
	}
}
