package running_test

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
)

// at returns a time in a week in which the unit of the tests started on the 10th at noon.
func at(day, hour, minute int) time.Time {
	return time.Date(2026, 3, day, hour, minute, 0, 0, time.UTC)
}

func TestARunIsDueOnceInANightAndAfterAnUpdate(t *testing.T) {
	plan := running.Schedule{Nightly: 90 * time.Minute, Platform: "1.4.0", Begun: at(10, 12, 0)}
	run := func(platform string, started time.Time) *running.Run {
		return &running.Run{Platform: platform, Started: started, State: running.Failed}
	}
	for name, test := range map[string]struct {
		last *running.Run
		now  time.Time
		want running.Reason
	}{
		"the other units are starting":        {nil, at(10, 12, 9), ""},
		"the first run":                       {nil, at(10, 12, 10), running.Update},
		"a new version":                       {run("1.3.9", at(10, 1, 30)), at(10, 12, 10), running.Update},
		"a unit that is being replaced":       {run("1.5.0", at(10, 13, 0)), at(10, 13, 1), ""},
		"the same version after a restart":    {run("1.4.0", at(10, 1, 31)), at(10, 12, 10), ""},
		"a night that the unit has missed":    {run("1.4.0", at(9, 1, 31)), at(10, 12, 10), running.Nightly},
		"a run that has failed in this night": {run("1.4.0", at(11, 1, 30)), at(11, 2, 0), ""},
		"just before the night":               {run("1.4.0", at(10, 12, 10)), at(11, 1, 29), ""},
		"the night":                           {run("1.4.0", at(10, 12, 10)), at(11, 1, 30), running.Nightly},
		"a run just before the night":         {run("1.4.0", at(11, 1, 29)), at(11, 1, 30), running.Nightly},
	} {
		if reason, due := plan.Due(test.last, test.now); reason != test.want || due != (test.want != "") {
			t.Errorf("%s: %q, %t", name, reason, due)
		}
	}
	elsewhere := time.FixedZone("elsewhere", 5*60*60)
	if reason, _ := plan.Due(run("1.4.0", at(11, 0, 0)), at(11, 1, 30).In(elsewhere)); reason != running.Nightly {
		t.Errorf("in another time zone: %q", reason)
	}
}
