// How long somebody goes on who has lost the platform (ADR-0032, E0-6; K02 LLD 6.4 and part 4, 4).

package checks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

// What the design says about the time until everybody knows.
const (
	// polling is how often a component reads the list of revocations (K02 LLD 6.4).
	polling = 10 * time.Second
	// comparing is the shortest interval between two comparisons with the identity provider, which the
	// configuration of the stand has, and noticing how late one may begin (K02 LLD 6.3 and 6.4).
	comparing = 5 * time.Minute
	noticing  = 5 * time.Second
	// tokenLife is how long a token of a person is good (K02 LLD 4.2), and clocks how far two clocks may be
	// apart when a component looks at its end (4.3).
	tokenLife = 5 * time.Minute
	clocks    = 30 * time.Second

	// busy is the time between two calls of somebody at work, and renewing how old their token may be
	// until K01 gets a new one. The design allows more, but then the last token would end by itself soon
	// after they have lost the platform.
	busy     = 500 * time.Millisecond
	renewing = 30 * time.Second
	// further is how long the check looks beyond a limit.
	further = 10 * time.Second
)

// limit is how long something may go on, and the place in the design that says so.
type limit struct {
	within time.Duration
	place  string
}

// departure is a way in which somebody loses the platform.
type departure struct {
	name   string
	person string
	// limits are those of the probes by their names.
	limits map[string]limit
	// prepare returns what takes the platform away from somebody who has signed in.
	prepare func(ctx context.Context, who *person) (leave func(ctx context.Context) error, err error)
}

// Revocations takes the platform away from people who are at work, and its certificate from a component, and
// measures how long they go on. The people are those of the group of K10 whom no other check needs.
func Revocations(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	calls := callers{stand: stand, units: units, single: true}
	if err := errors.Join(stand.Ready(ctx), calls.released(ctx)); err != nil {
		return fmt.Errorf("the platform is not ready before: %w", err)
	}
	office, err := stand.Administrator()
	if err != nil {
		return err
	}
	defer office.Close()
	var (
		group  sync.WaitGroup
		series = departures(office)
		rows   = make([]strings.Builder, len(series))
		faults = make([]error, len(series)+1)
	)
	for index, each := range series {
		group.Go(func() {
			for _, one := range each {
				if err := calls.depart(ctx, one, &rows[index]); err != nil {
					faults[index] = errors.Join(faults[index], fmt.Errorf("%s: %w", one.name, err))
				}
			}
		})
	}
	group.Go(func() { faults[len(series)] = calls.withdrawn(ctx) })
	group.Wait()
	table := "| What happened | What went on | For | At most | The design says so in | Why it ended |\n" +
		"|---|---|---|---|---|---|\n"
	for index := range rows {
		table += rows[index].String()
	}
	fmt.Print(table)
	return errors.Join(append(faults, summed("How long somebody goes on who has lost the platform", table))...)
}

// departures returns the ways to lose the platform. Those of a series happen one after the other. Two people
// are disabled, because nobody knows how far away the next comparison is when the first one is: the second
// one follows right after a comparison and so waits for almost a whole interval.
func departures(office *outside.Administrator) [][]departure {
	disabled := departure{
		name: "disabled at the identity provider, which does not push", person: "model-admins-4",
		limits: map[string]limit{
			asking:   {comparing + noticing + polling, "K02 LLD 6.4"},
			changing: {comparing + noticing, "K02 LLD 6.4"},
		},
		prepare: func(_ context.Context, who *person) (func(context.Context) error, error) {
			return func(ctx context.Context) error { return office.Disable(ctx, who.name) }, nil
		},
	}
	next := disabled
	next.name, next.person = "the same right after a comparison", "model-admins-5"
	return [][]departure{
		{{
			name: "suspended with a push of the identity provider", person: "model-admins-3",
			limits: map[string]limit{asking: {polling, "K02 LLD 6.4"}, changing: {0, "K02 LLD part 4, 4"}},
			prepare: func(ctx context.Context, who *person) (func(context.Context) error, error) {
				id, err := office.Enrol(ctx, who.name)
				if err == nil && id != string(who.id) {
					err = fmt.Errorf("the platform knows them as %s after the push, and as %s before", id, who.id)
				}
				return func(ctx context.Context) error { return office.Suspend(ctx, id) }, err
			},
		}},
		{disabled, next},
		{{
			name: "signed out", person: "model-admins-6",
			limits: map[string]limit{
				asking: {tokenLife + clocks, "K02 LLD part 4, 4 and 4.3"}, changing: {0, "K02 LLD part 4, 4"},
			},
			prepare: func(_ context.Context, who *person) (func(context.Context) error, error) {
				return who.signOut, nil
			},
		}},
	}
}

// signOut ends the session of somebody, as K01 does when they sign out.
func (p *person) signOut(ctx context.Context) error {
	ctx, end := callctx.With(ctx, callctx.NewCall("system.sessions"))
	defer end()
	_, err := p.calls.Call(ctx, "endSession", client.Input{
		Path: map[string]string{"session": string(p.visit)},
	}, nil)
	return err
}

// depart takes the platform away from somebody who is at work, and writes a line about everything that goes
// on for a while. The time counts from the moment at which whoever has done it says that it is done.
func (c callers) depart(ctx context.Context, one departure, table *strings.Builder) error {
	who, err := c.arrive(ctx, one.person)
	if err != nil {
		return fmt.Errorf("%s signs in: %w", one.person, err)
	}
	leave, err := one.prepare(ctx, who)
	if err != nil {
		return err
	}
	watched, err := c.work(ctx, who)
	if err != nil {
		return err
	}
	left, err := one.happens(ctx, watched, leave)
	if err != nil {
		return err
	}
	var faults []error
	for _, each := range watched {
		allowed := one.limits[each.name]
		found := each.afterLeaving(left, allowed.within)
		fmt.Fprintf(table, "| %s | %s | %s | %s | %s | %s |\n",
			one.name, each.name, rounded(found.last), allowed.within, allowed.place, found.why())
		for _, fault := range found.faults {
			faults = append(faults, fmt.Errorf("%s: %s", each.name, fault))
		}
	}
	return errors.Join(faults...)
}

// happens lets somebody work, takes the platform away from them, and waits until nothing goes on any more.
// It returns the span in which it was taken away.
func (d departure) happens(
	ctx context.Context, watched []*series, leave func(context.Context) error,
) (left span, err error) {
	end, stop := context.WithCancel(ctx)
	var group sync.WaitGroup
	defer group.Wait()
	defer stop()
	for _, each := range watched {
		group.Go(func() { each.keep(end, ctx) })
	}
	if err := pass(ctx, before); err != nil {
		return left, err
	}
	left.from = time.Now()
	if err := leave(ctx); err != nil {
		return left, err
	}
	left.until = time.Now()
	return left, d.ends(ctx, watched)
}

// arrive signs somebody in.
func (c callers) arrive(ctx context.Context, name string) (*person, error) {
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	return c.signIn(ctx, name)
}

// work returns what somebody at work does again and again: they ask K10 something with the newest token that
// K01 has got for them, and K01 gets a new one.
func (c callers) work(ctx context.Context, who *person) ([]*series, error) {
	models, err := c.client(ctx, entrance, catalogueContract, &newest{who: who})
	if err != nil {
		return nil, err
	}
	asks, gets := question(models, who), change(who)
	asks.pause, gets.pause = busy, busy
	return []*series{{probe: asks}, {probe: gets}}, nil
}

// ends waits until nothing goes on any more, or until every limit is over.
func (d departure) ends(ctx context.Context, watched []*series) error {
	var longest time.Duration
	for _, each := range d.limits {
		longest = max(longest, each.within)
	}
	for end := time.Now().Add(longest + further); time.Now().Before(end); {
		over := true
		for _, each := range watched {
			over = over && each.over(time.Now())
		}
		if over {
			return nil
		}
		if err := pass(ctx, time.Second); err != nil {
			return err
		}
	}
	return nil // What still goes on now is too late, and the judgement says so.
}
