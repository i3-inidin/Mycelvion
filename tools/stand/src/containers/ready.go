// Whether the units can do their work, and when each of them could for the first time.

package containers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

// readyWait bounds how long it may take until every unit has heard from all others that it needs.
const readyWait = 2 * time.Minute

// Arrival says when a unit was ready. One that was not has no time.
type Arrival struct {
	Place string
	At    time.Time
}

// Ready waits until every unit says that it can do its work. Those that cannot are in the error, with
// their reasons.
func (s *Stand) Ready(ctx context.Context) error {
	_, err := s.Arrivals(ctx)
	return err
}

// Arrivals waits as Ready does. It returns the units in the order in which they were ready, and at the
// end those that were not.
func (s *Stand) Arrivals(ctx context.Context) ([]Arrival, error) {
	waiting := places(s.installation.Units)
	var arrivals []Arrival
	err := retry(ctx, readyWait, func() error {
		reasons, at := make([]error, len(waiting)), make([]time.Time, len(waiting))
		var group sync.WaitGroup
		for index, place := range waiting {
			group.Go(func() {
				if reason := s.ready(ctx, place); reason != nil {
					reasons[index] = fmt.Errorf("%s: %w", place, reason)
				}
				at[index] = time.Now()
			})
		}
		group.Wait()
		var missing []string
		for index, reason := range reasons {
			if reason != nil {
				missing = append(missing, waiting[index])
			} else {
				arrivals = append(arrivals, Arrival{waiting[index], at[index]})
			}
		}
		waiting = missing
		return errors.Join(reasons...)
	})
	slices.SortFunc(arrivals, func(a, b Arrival) int { return a.At.Compare(b.At) })
	for _, place := range waiting {
		arrivals = append(arrivals, Arrival{Place: place})
	}
	return arrivals, err
}

// Began returns when the start of the installation began: that is when its file for Compose was written.
func (s *Stand) Began() (time.Time, error) {
	file, err := os.Stat(s.path("compose.json"))
	if err != nil {
		return time.Time{}, err
	}
	return file.ModTime(), nil
}

// Fault returns why a unit cannot do its work, in its own words, or nil.
func (s *Stand) Fault(ctx context.Context, workload string) error {
	return s.ready(ctx, s.place(workload))
}

// ready asks a unit in its container, because it tells nobody else.
func (s *Stand) ready(ctx context.Context, place string) error {
	given := []string{"compose", "--file", s.path("compose.json"), "exec", "--no-TTY", place, "/unit", "-health"}
	said, err := exec.CommandContext(ctx, "docker", given...).CombinedOutput() //nolint:gosec // only our own arguments
	if err != nil {
		return errors.New(cmp.Or(strings.TrimSpace(string(said)), err.Error()))
	}
	return nil
}
