// Tests of the reports about versions in shadow mode in a real PostgreSQL server.

package postgres_test

import (
	"reflect"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

func TestNumbersOfAllInstancesAddUp(t *testing.T) {
	sets, _ := proposed(t, 2)
	if report, err := sets.Report(t.Context(), "sales"); err != nil || report != nil {
		t.Errorf("a report without shadow mode: %+v, %v", report, err)
	}
	inShadow := func(when string, expected int) {
		t.Helper()
		found, err := sets.InShadow(t.Context())
		if err != nil || len(found) != expected || expected > 0 && found[0].Policies == "" {
			t.Errorf("%s: in shadow mode are %+v, %v", when, found, err)
		}
	}
	reported := func(number int, since lifecycle.Version, comparison decision.Comparison) {
		t.Helper()
		expected := &lifecycle.Report{Area: "sales", Number: number, Since: since.Changed, Comparison: comparison}
		report, err := sets.Report(t.Context(), "sales")
		if err != nil || !reflect.DeepEqual(report, expected) {
			t.Errorf("reported is %+v, %v, expected %+v", report, err, expected)
		}
	}
	first := enforce(t, sets, 1, lifecycle.ToShadow)
	inShadow("version 1", 1)
	permits, ends := decision.Change{Allowed: true, Action: "read", Rule: "sales.read"}, decision.Change{Action: "read"}
	const instances, times = 4, 5
	var all sync.WaitGroup
	for range instances {
		all.Go(func() {
			for range times {
				err := sets.Count(t.Context(), "sales", 1, decision.Comparison{
					Compared: 7, Skipped: 1, Changed: map[decision.Change]int{permits: 2, ends: 1},
				})
				if err != nil {
					t.Error(err)
				}
			}
		})
	}
	all.Wait()
	sum := decision.Comparison{Compared: 140, Skipped: 20, Changed: map[decision.Change]int{permits: 40, ends: 20}}
	reported(1, first, sum)

	// The report stays when the version comes into force, until the next one is in shadow mode.
	enforce(t, sets, 1, lifecycle.ToActivate)
	inShadow("version 1 in force", 0)
	reported(1, first, sum)
	second := enforce(t, sets, 2, lifecycle.ToShadow)
	inShadow("version 2", 1)
	reported(2, second, decision.Comparison{Changed: map[decision.Change]int{}})
}
