// What the calls of somebody who has lost the platform say.

package checks

import (
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

func TestHowLongSomebodyMayGoOn(t *testing.T) {
	refusal, defect := failed(t, "k10", "forbidden.identity"), failed(t, "k10", "internal.unexpected")
	halt := failed(t, "k10", "halted.evidence")
	from := func(first int, err error) func(int) error {
		return func(second int) error {
			if second >= first {
				return err
			}
			return nil
		}
	}
	for name, test := range map[string]struct {
		failing func(int) error
		within  time.Duration
		fault   bool
	}{
		"refused at once":             {from(0, refusal), 0, false},
		"refused within the limit":    {from(4, refusal), 3 * time.Second, false},
		"refused too late":            {from(6, refusal), 3 * time.Second, true},
		"never refused":               {from(20, refusal), 20 * time.Second, true},
		"a defect is no refusal":      {from(4, defect), 3 * time.Second, true},
		"a halt is no refusal":        {from(4, halt), 3 * time.Second, true},
		"it did not work before":      {from(-2, refusal), 3 * time.Second, true},
		"one call fails before":       {from(-1, refusal), 3 * time.Second, true},
		"refused right after leaving": {from(1, refusal), 0, false},
	} {
		made, gone := during(test.failing)
		found := made.afterLeaving(span{gone.from, gone.from}, test.within)
		if test.fault != (len(found.faults) > 0) {
			t.Errorf("%s: faults %q", name, found.faults)
		}
	}
}

func TestOnlyARefusalTurnsSomebodyAway(t *testing.T) {
	said := func(code string) error {
		return &client.Declared{Status: http.StatusBadRequest, Body: []byte(`{"error":"` + code + `"}`)}
	}
	// The same with the problem in it, as K02 answers a component.
	both := func(code, reason string) error {
		return problem.Shared("k01").New("unavailable.provider", problem.WithCause(&client.Declared{
			Status:  http.StatusBadRequest,
			Body:    []byte(`{"error":"` + code + `"}`),
			Problem: answer(t, "k02", reason, nil),
		}))
	}
	for name, test := range map[string]struct {
		err  error
		away bool
	}{
		"a unit":                               {failed(t, "k10", "forbidden.identity"), true},
		"a unit with a fault":                  {failed(t, "k10", "internal.unexpected"), false},
		"the token endpoint":                   {said("invalid_grant"), true},
		"a wrong proof":                        {said("invalid_dpop_proof"), false},
		"the token endpoint, with the problem": {both("invalid_grant", "forbidden.denied"), true},
		"a wrong proof, with the problem":      {both("invalid_dpop_proof", "forbidden.denied"), false},
		"a halt":                               {both("temporarily_unavailable", "halted.keys"), false},
		"a halt that looks like a refusal":     {both("invalid_grant", "halted.keys"), false},
		"a defect that looks like a refusal":   {both("invalid_grant", "internal.unexpected"), false},
	} {
		if turnedAway(test.err) != test.away {
			t.Errorf("%s: %v", name, test.err)
		}
	}
}

func TestNothingGoesOnOnlyAfterAWhile(t *testing.T) {
	made, gone := during(func(second int) error {
		if second >= 3 {
			return failed(t, "k10", "forbidden.identity")
		}
		return nil
	})
	if made.over(gone.from.Add(6 * time.Second)) {
		t.Error("a call that worked a moment ago does not count")
	}
	if !made.over(gone.from.Add(12 * time.Second)) {
		t.Error("refusals for a while are not enough")
	}
	if made.over(gone.from.Add(time.Minute)) {
		t.Error("it is over without any call")
	}
}

func TestAUnitMustShutInTime(t *testing.T) {
	table, err := shutting([]stop{{"k03", 200 * time.Second}, {"k01", 4 * time.Second}, {"k02", 90 * time.Second}})
	expected := "| Units | Half | Longest | Slowest unit | At most | The design says so in |\n" +
		"|---|---|---|---|---|---|\n| 3 | 1m30s | 3m20s | k03 | 5m0s | K22 LLD 5 |\n"
	if err != nil || table != expected {
		t.Errorf("%v\n%s", err, table)
	}
	if _, err := shutting([]stop{{"k03", 302 * time.Second}}); err == nil {
		t.Error("a unit may take connections for too long")
	}
}
