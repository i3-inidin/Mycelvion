// What becomes of the platform while a part of it is away (ADR-0032, stage 0; chapters on failures in the
// LLDs of K02, K03, K13, K14, K18 and K22).

package checks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

// What a component may go on with after it has last heard from another one.
const (
	// facts are what K03 knows about a person from K02 (K03 LLD 9).
	facts = 10 * time.Second
	// haltState is what everybody knows from K14 (ADR-0014).
	haltState = 30 * time.Second
	// silence is how long the evidence chain may say nothing until K14 has stopped everything (K14 LLD 4).
	silence = haltState + 3*time.Second
	// majority is how long a node of K14 vouches for the state after it has last heard that most nodes agree
	// (K14 LLD 3).
	majority = 3 * time.Second

	// arrivals is how long something is away that people need to sign in: long enough for one of them to give
	// up, who waits 10 s at each of several steps.
	arrivals = 45 * time.Second

	// before is how long the probes run until something happens.
	before = 3 * time.Second
	// patience bounds how long it may take until everything works again without help. When everything was
	// away, Keycloak has to start first, which takes longest.
	patience      = time.Minute
	patienceOfAll = 3 * time.Minute
)

// outage is a part of the platform that goes away for a while.
type outage struct {
	name string
	// away names the containers. Without a name it is all of them.
	away []string
	// hangs says that they do not lose their power, but take calls and answer nobody.
	hangs bool
	lasts time.Duration
	// stops has the probes that can get nothing any more, each with the time after which at the latest. All
	// others go on as if nothing had happened.
	stops map[string]time.Duration
}

var outages = []outage{
	{name: "K22", away: []string{"k22"}, lasts: 20 * time.Second},
	{
		name: "K01", away: []string{"k01"}, lasts: arrivals,
		stops: map[string]time.Duration{signing: 0},
	},
	{name: "the event transport", away: []string{containers.Events}, lasts: 20 * time.Second},
	{name: "one node of K14", away: []string{"k14-2"}, lasts: 40 * time.Second},
	{name: "all nodes of K14, but not for long", away: []string{"k14-1", "k14-2", "k14-3"}, lasts: 10 * time.Second},
	{
		name: "two of the three nodes of K14", away: []string{"k14-1", "k14-3"}, lasts: 45 * time.Second,
		stops: map[string]time.Duration{asking: haltState + majority, wrapping: haltState + majority},
	},
	{
		name: "the identity provider", away: []string{containers.Provider}, lasts: arrivals,
		stops: map[string]time.Duration{signing: 0},
	},
	{
		name: "K02", away: []string{"k02", "k02-directory", "k02-reconciler"}, lasts: 20 * time.Second,
		stops: map[string]time.Duration{asking: facts, changing: 0, signing: 0},
	},
	{
		name: "K03", away: []string{"k03"}, lasts: 10 * time.Second,
		stops: map[string]time.Duration{asking: 0},
	},
	{
		name: "K03, which hangs", away: []string{"k03"}, hangs: true, lasts: 15 * time.Second,
		stops: map[string]time.Duration{asking: 0},
	},
	{
		name: "K18", away: []string{"k18"}, lasts: 20 * time.Second,
		stops: map[string]time.Duration{changing: 0, signing: 0, wrapping: 0},
	},
	{
		name: "the database", away: []string{containers.Database}, lasts: 20 * time.Second,
		stops: map[string]time.Duration{asking: 0, changing: 0, signing: 0, wrapping: 0},
	},
	{
		name: "K13, which hangs", away: []string{"k13"}, hangs: true, lasts: 20 * time.Second,
		stops: map[string]time.Duration{asking: 0, changing: 0, signing: 0},
	},
	{
		name: "K13", away: []string{"k13"}, lasts: 45 * time.Second,
		stops: map[string]time.Duration{asking: 0, changing: 0, signing: 0, wrapping: silence},
	},
	{
		name: "everything", lasts: 10 * time.Second,
		stops: map[string]time.Duration{asking: 0, changing: 0, signing: 0, wrapping: 0},
	},
}

// errNotWhole says that an outage has left something behind. The next one could not show anything then.
var errNotWhole = errors.New("afterwards not everything is back")

// needed are the units without which a probe gets nothing sooner or later.
var needed = []string{"k01", "k02", "k03", "k10", "k13", "k14", "k18", "k22"}

// strangers is the outage of all units that no probe needs. Nothing may stop: a component does not depend on
// more than the design says.
func strangers(units *installation.Installation) outage {
	gone := outage{name: "all units that nobody needs for this", lasts: 20 * time.Second}
	for _, unit := range units.Units {
		if !slices.Contains(needed, unit.Workload) {
			gone.away = append(gone.away, unit.Places()...)
		}
	}
	return gone
}

// Outages takes one part of the platform after the other away while people and components go on with their
// work. What needs the part has to stop in time and with a halt, and everything else has to go on. Nobody
// may get anything without an entry in the evidence chain. When the part is back, everything has to work
// again without help: every container runs, and every unit is ready.
func Outages(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	calls := callers{stand: stand, units: units, single: true}
	table := &strings.Builder{}
	table.WriteString("| Away | For | Probe | Calls that got something | Went on for | Back after | Longest wait | " +
		"Why the others failed |\n|---|---|---|---|---|---|---|---|\n")
	account := &restarts{}
	counted, err := stand.Restarts(ctx)
	account.begin(counted)
	faults := []error{err}
	for _, each := range append([]outage{strangers(units)}, outages...) {
		err := calls.outage(ctx, each, table)
		if err != nil {
			faults = append(faults, fmt.Errorf("without %s: %w", each.name, err))
		}
		if counted, lost := stand.Restarts(ctx); lost != nil {
			faults = append(faults, lost)
		} else {
			account.after(each, counted)
		}
		if errors.Is(err, errNotWhole) {
			faults = append(faults, fmt.Errorf("no outage was tried after %s", each.name))
			break
		}
	}
	fmt.Print(table, "\n", account.text())
	return errors.Join(append(faults,
		summed("What happens while a part of the platform is away", table.String()),
		summed("Programs that ended by themselves and were started again", account.text()))...)
}

// outage lets one outage happen and checks what it does.
func (c callers) outage(ctx context.Context, each outage, table *strings.Builder) error {
	if err := errors.Join(c.stand.Ready(ctx), c.released(ctx)); err != nil {
		return fmt.Errorf("the platform is not ready before: %w", err)
	}
	watched, gone, err := c.suffer(ctx, each)
	if gone.from.IsZero() {
		return err
	}
	faults := []error{err}
	for _, one := range watched {
		within, stops := each.stops[one.name]
		found := one.judge(gone, effect{stops, within}, each.takes(one.asks))
		found.row(table, each, one)
		for _, fault := range found.faults {
			faults = append(faults, fmt.Errorf("%s: %s", one.name, fault))
		}
		if err := c.proven(ctx, one); err != nil {
			faults = append(faults, fmt.Errorf("%s: %w", one.name, err))
		}
	}
	if err := c.stand.Whole(ctx); err != nil {
		faults = append(faults, fmt.Errorf("%w: %w", errNotWhole, err))
	}
	return errors.Join(faults...)
}

// takes reports whether one of some containers goes away.
func (o outage) takes(places []string) bool {
	return len(o.away) == 0 || slices.ContainsFunc(places, func(place string) bool {
		return slices.Contains(o.away, place)
	})
}

// suffer keeps the probes running before, during and after an outage. It returns what they got and when the
// part was away.
func (c callers) suffer(ctx context.Context, each outage) ([]*series, span, error) {
	watched, err := c.probes(ctx)
	if err != nil {
		return nil, span{}, err
	}
	end, stop := context.WithCancel(ctx)
	defer stop()
	var group sync.WaitGroup
	for _, one := range watched {
		group.Go(func() { one.keep(end, ctx) })
	}
	gone, err := c.away(ctx, each)
	if err == nil {
		err = c.recovered(ctx, each, watched)
	}
	stop()
	group.Wait()
	return watched, gone, err
}

// away takes the part away and brings it back.
func (c callers) away(ctx context.Context, each outage) (span, error) {
	take, bring := c.stand.Kill, c.stand.Revive
	if each.hangs {
		take, bring = c.stand.Freeze, c.stand.Thaw
	}
	if err := pass(ctx, before); err != nil {
		return span{}, err
	}
	if err := take(ctx, each.away...); err != nil {
		return span{}, err
	}
	gone := span{from: time.Now()}
	err := pass(ctx, each.lasts)
	gone.until = time.Now()
	return gone, errors.Join(err, bring(ctx, each.away...))
}

// recovered waits until all probes get what they ask for again.
func (c callers) recovered(ctx context.Context, each outage, watched []*series) error {
	wait := patience
	if len(each.away) == 0 {
		wait = patienceOfAll
	}
	return until(ctx, wait+calm, func() error {
		var missing []string
		for _, one := range watched {
			if !one.calmed(time.Now()) {
				missing = append(missing, one.name)
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf("%s after its return there is still trouble with: %s", wait, strings.Join(missing, ", "))
		}
		return nil
	})
}

// pass lets time go by.
func pass(ctx context.Context, duration time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(duration):
		return nil
	}
}

// row writes what a probe got as a line of the table.
func (f *finding) row(table *strings.Builder, each outage, one *series) {
	lasted, back := "all the time", "-"
	if _, stops := each.stops[one.name]; stops {
		lasted = rounded(f.last)
	}
	if f.failed > 0 {
		back = rounded(f.back)
	}
	fmt.Fprintf(table, "| %s | %s | %s | %d of %d | %s | %s | %s | %s |\n", each.name, each.lasts, one.name,
		one.given(), len(one.outcomes), lasted, back, rounded(f.longest), f.why())
}

// summed adds the table to the summary of a run in CI, if this is one.
func summed(title, table string) error {
	place := os.Getenv("GITHUB_STEP_SUMMARY")
	if place == "" {
		return nil
	}
	summary, err := os.OpenFile(place, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // CI names it
	if err != nil {
		return err
	}
	_, err = summary.WriteString("## " + title + "\n\n" + table + "\n")
	return errors.Join(err, summary.Close())
}
