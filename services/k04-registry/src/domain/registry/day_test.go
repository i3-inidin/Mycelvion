package registry_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

func TestAMonthLaterIsNeverInTheMonthAfter(t *testing.T) {
	for _, one := range []struct {
		from   string
		months int
		want   string
	}{
		{"2026-12-30", 12, "2027-12-30"}, {"2026-12-30", 6, "2027-06-30"}, {"2026-08-31", 6, "2027-02-28"},
		{"2027-08-31", 6, "2028-02-29"}, {"2028-02-29", 12, "2029-02-28"}, {"2026-05-31", 6, "2026-11-30"},
	} {
		var day registry.Day
		if err := day.UnmarshalText([]byte(one.from)); err != nil {
			t.Fatal(err)
		}
		if later := day.Plus(one.months); later.String() != one.want {
			t.Errorf("%s and %d months: %s, not %s", one.from, one.months, later, one.want)
		}
	}
}

func TestADayEndsWithTheNextOne(t *testing.T) {
	var day registry.Day
	if err := day.UnmarshalText([]byte("2026-12-31")); err != nil {
		t.Fatal(err)
	}
	if next := registry.DayOf(day.End()); next.String() != "2027-01-01" || !next.After(day) || day.After(day) {
		t.Errorf("after %s comes %s", day, next)
	}
	if err := day.UnmarshalText([]byte("2026-13-01")); err == nil {
		t.Error("a month that does not exist")
	}
}
