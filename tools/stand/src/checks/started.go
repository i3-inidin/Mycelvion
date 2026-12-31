// How long the start of the platform took, so that a slow one explains itself.

package checks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
)

// lastUnits is how many units the table of the start names: the last ones that were ready.
const lastUnits = 5

// started waits until every unit is ready. It shows how long that took since the beginning of the start, and
// which units were the last, also when some are missing.
func started(ctx context.Context, stand *containers.Stand) error {
	began, err := stand.Began()
	if err != nil {
		return err
	}
	answered := time.Now()
	arrivals, missing := stand.Arrivals(ctx)
	table := startTable(began, answered, arrivals)
	fmt.Print(table)
	return errors.Join(missing, summed("How long the platform took to start", table))
}

// startTable names the last units, the last one first, and every unit that was not ready. All answered some
// time before they were ready, which is when the stand began to ask them.
func startTable(began, answered time.Time, arrivals []containers.Arrival) string {
	var table strings.Builder
	fmt.Fprintf(&table, "Every unit answered %s after the beginning. The last ones that could do their work:\n\n"+
		"| Unit | Ready after | Of that, after all answered |\n|---|---|---|\n", rounded(answered.Sub(began)))
	named := 0
	for _, each := range slices.Backward(arrivals) {
		switch {
		case each.At.IsZero():
			fmt.Fprintf(&table, "| %s | not ready | - |\n", each.Place)
		case named < lastUnits:
			named++
			fmt.Fprintf(&table, "| %s | %s | %s |\n", each.Place, rounded(each.At.Sub(began)),
				rounded(each.At.Sub(answered)))
		}
	}
	return table.String()
}
