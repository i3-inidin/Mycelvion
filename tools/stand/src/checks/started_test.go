// The table of the start names those that everybody waited for.

package checks

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
)

func TestTheStartNamesTheLastUnitsAndTheMissingOnes(t *testing.T) {
	began := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	answered := began.Add(2 * time.Minute)
	var arrivals []containers.Arrival
	for index := range lastUnits + 2 {
		arrivals = append(arrivals, containers.Arrival{
			Place: fmt.Sprintf("k%02d", index), At: answered.Add(time.Duration(index) * time.Second),
		})
	}
	arrivals = append(arrivals, containers.Arrival{Place: "k99"})
	table := startTable(began, answered, arrivals)
	for _, line := range []string{
		"Every unit answered 2m0s after the beginning.",
		"|---|---|---|\n| k99 | not ready | - |\n| k06 | 2m6s | 6s |\n| k05 | 2m5s | 5s |\n",
	} {
		if !strings.Contains(table, line) {
			t.Errorf("%q is missing in\n%s", line, table)
		}
	}
	if !strings.HasSuffix(table, "| k02 | 2m2s | 2s |\n") {
		t.Errorf("the table does not end with the last five:\n%s", table)
	}
}
