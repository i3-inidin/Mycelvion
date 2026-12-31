// How a halt reaches every unit, and how it ends (ADR-0014; ADR-0032, E0-6; K14 LLD 4).

package checks

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/trial"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

const (
	// prompt is how long it may take from the order of a halt until every unit stops (K14 LLD 4).
	prompt = 2 * time.Second
	// repeats is how often that is measured.
	repeats = 5
	// between is the time from the answer of a unit to the next question.
	between = 10 * time.Millisecond
	// silentNode is the instance of K14 that hangs in the last measurement.
	silentNode = "k14-2"
)

// relayed are the units that ask K14 for what they show or order, and go on during a halt themselves.
var relayed = []string{"k01", "k21"}

// gate is the call by which a unit shows whether it has heard of a halt.
type gate struct {
	edge
	calls *client.Client
	// ask makes the call when a sample would be refused for another reason first.
	ask func(ctx context.Context) error
}

// stopped asks a unit once. It reports whether it refuses because of a halt.
func (g gate) stopped(ctx context.Context) (bool, error) {
	call := callctx.NewCall("operations")
	if g.person != "" {
		call.Token = &callctx.Token{Subject: g.person}
	}
	ctx, end := callctx.With(ctx, call)
	defer end()
	if g.ask == nil {
		refusal, err := trial.Call(ctx, g.calls, g.operation)
		return refusal != nil && refusal.HasReason("halted.halt"), err
	}
	err := g.ask(ctx)
	if refusal, refused := client.Received(err); refused {
		return refusal.HasReason("halted.halt"), nil
	}
	return false, err
}

// Halts lets two people halt the whole installation, looks at which call every unit shows it, and measures
// how long that takes: several times, and once while an instance of K14 hangs. Every halt needs two people
// for its release, and after it everything works again.
func Halts(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	if err := stand.Ready(ctx); err != nil {
		return fmt.Errorf("not every unit can do its work:\n%w", err)
	}
	calls := callers{stand: stand, units: units, single: true}
	if err := calls.released(ctx); err != nil {
		return err
	}
	who, err := calls.officers(ctx)
	if err != nil {
		return err
	}
	gates, err := who.discover(ctx)
	if err != nil {
		return err
	}
	table := &strings.Builder{}
	table.WriteString("| Halt | Units | Half | 99 of 100 | Longest | Slowest unit |\n|---|---|---|---|---|---|\n")
	err = who.measure(ctx, gates, trialRun{"all instances of K14 work", repeats, prompt}, table)
	if hangErr := stand.Freeze(ctx, silentNode); hangErr != nil {
		return errors.Join(err, hangErr)
	}
	hangs := who.measure(ctx, gates, trialRun{"one instance of K14 hangs", 1, haltState}, table)
	err = errors.Join(err, hangs, stand.Thaw(ctx, silentNode))
	fmt.Print(table)
	return errors.Join(err, summed("How long a halt takes to stop every unit", table.String()))
}

// discover lets both officers halt the installation, waits until every unit that must stop does so, and
// returns the call at which each of them showed it. Then both release the halt.
func (o *officers) discover(ctx context.Context) ([]gate, error) {
	id, state, err := o.call(ctx, o.first, "orderHalt", "", order(""))
	if err := inState(state, "pending", err); err != nil {
		return nil, fmt.Errorf("a halt of the installation by one person: %w", err)
	}
	_, _, err = o.call(ctx, o.first, "confirmHalt", id, nil)
	if err := expected(err, "k14.conflict.same_person"); err != nil {
		return nil, fmt.Errorf("the same person confirms the halt: %w", err)
	}
	_, state, err = o.call(ctx, o.second, "confirmHalt", id, nil)
	if err := inState(state, "active", err); err != nil {
		return nil, fmt.Errorf("a halt that a second person has confirmed: %w", err)
	}
	gates, err := o.gates(ctx)
	return gates, errors.Join(err, o.release(ctx, id, gates))
}

// gates returns for every unit that follows halts the first call that it refuses because of the halt in
// force. Calls that only read come first, because they are made again and again later.
func (o *officers) gates(ctx context.Context) ([]gate, error) {
	signing, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	who, err := o.signIn(signing, "staff-1")
	if err != nil {
		return nil, fmt.Errorf("somebody signs in during a halt: %w", err)
	}
	from := &relays{callers: o.callers, who: who, made: map[string]*relay{}}
	var (
		found []gate
		deaf  []error
	)
	for _, unit := range o.units.Units {
		if !slices.Contains(unit.Calls, haltContract) || slices.Contains(relayed, unit.Workload) {
			continue
		}
		if o.isOnlyOutside(unit) {
			fmt.Printf("%s was not asked: only strangers call it, and nothing is offered to them here\n", unit.Workload)
			continue
		}
		var one *gate
		err := until(ctx, haltState, func() error {
			one = o.gate(ctx, unit, from)
			if one == nil {
				return fmt.Errorf("no operation of %s stops because of the halt", unit.Workload)
			}
			return nil
		})
		if err != nil {
			deaf = append(deaf, err)
			continue
		}
		fmt.Printf("%s stops at %s\n", unit.Workload, one)
		found = append(found, *one)
	}
	return found, errors.Join(deaf...)
}

// isOnlyOutside reports whether nobody calls a unit inside the installation, as k01-front. What such a unit
// has for strangers is off in the stand, and it says so before it looks at halts. Its own tests switch it on
// and halt it.
func (o *officers) isOnlyOutside(unit installation.Unit) bool {
	hasWork := func(each edge) bool { return !asksForHealth(each.operation) }
	return unit.Door != "" && !slices.ContainsFunc((&round{stand: o.stand, units: o.units}).edges(unit), hasWork)
}

// gate returns the first call that a unit refuses because of the halt in force, or nil. Every unit says how
// it is during a halt, too.
func (o *officers) gate(ctx context.Context, unit installation.Unit, from *relays) *gate {
	if unit.Workload == o.units.Provider(keyContract) {
		return o.keys(ctx, unit)
	}
	edges := (&round{stand: o.stand, units: o.units, person: from.who.id}).edges(unit)
	slices.SortStableFunc(edges, func(a, b edge) int { return cmp.Compare(weight(a), weight(b)) })
	for _, each := range edges {
		if asksForHealth(each.operation) || !allows(each.operation, each.caller) {
			continue
		}
		calls, err := o.clientOf(ctx, each.caller, unit.Workload, each.operation.Contract(), from.of(each.caller))
		if err != nil {
			continue
		}
		one := gate{edge: each, calls: calls}
		if halted, _ := one.stopped(ctx); halted {
			return &one
		}
	}
	return nil
}

// keys returns the question for a data key if K18 refuses it because of the halt in force, or nil. K18 looks
// first whether a purpose is one of the caller, so it never gets to the halt with a sample.
func (o *officers) keys(ctx context.Context, unit installation.Unit) *gate {
	vault, err := o.client(ctx, "k17", keyContract, nil)
	if err != nil {
		return nil
	}
	operation, _ := o.units.Contract(keyContract).Operation("wrap")
	one := gate{edge{unit, operation, "k17", ""}, vault, wrap(vault).ask}
	if halted, _ := one.stopped(ctx); !halted {
		return nil
	}
	return &one
}

// weight sorts calls: those that only read first.
func weight(of edge) int {
	if of.operation.Method == http.MethodGet {
		return 0
	}
	return 1
}

// trialRun is one measurement: under which circumstances, how often, and how long a halt may take then.
type trialRun struct {
	name   string
	times  int
	within time.Duration
}

// measure halts the installation again and again and writes a line about how long it takes until every
// unit stops, counted from the moment at which the officer sends the order.
func (o *officers) measure(ctx context.Context, gates []gate, of trialRun, table *strings.Builder) error {
	var took []stop
	for number := range of.times {
		all, err := o.once(ctx, gates, fmt.Sprintf("stand/%d", number+1), of.within)
		took = append(took, all...)
		if err != nil {
			return fmt.Errorf("while %s: %w", of.name, err)
		}
	}
	slices.SortFunc(took, func(a, b stop) int { return cmp.Compare(a.after, b.after) })
	at := func(share float64) time.Duration { return took[int(share*float64(len(took)-1))].after }
	last := took[len(took)-1]
	fmt.Fprintf(table, "| %d times, while %s | %d | %s | %s | %s | %s |\n", of.times, of.name, len(gates),
		at(0.5).Round(time.Millisecond), at(0.99).Round(time.Millisecond),
		last.after.Round(time.Millisecond), last.unit)
	if last.after > of.within {
		return fmt.Errorf("while %s: %s stops only after %s", of.name, last.unit, last.after)
	}
	return nil
}

// stop is how long a unit went on after the order of a halt.
type stop struct {
	unit  string
	after time.Duration
}

// once halts the installation, asks every unit until it stops, and releases the halt.
func (o *officers) once(
	ctx context.Context, gates []gate, review string, within time.Duration,
) ([]stop, error) {
	var (
		group sync.WaitGroup
		took  = make([]stop, len(gates))
		began = time.Now()
	)
	for index, each := range gates {
		group.Go(func() { took[index] = each.wait(ctx, began, 2*within+haltState) })
	}
	id, state, err := o.call(ctx, o.first, "orderHalt", "", order(review))
	group.Wait()
	if err := inState(state, "active", err); err != nil {
		return took, fmt.Errorf("a halt of the installation with a review: %w", err)
	}
	return took, o.release(ctx, id, gates)
}

// wait asks a unit until it stops, or until the time for it is over.
func (g gate) wait(ctx context.Context, began time.Time, patience time.Duration) stop {
	for {
		halted, _ := g.stopped(ctx)
		took := time.Since(began)
		if halted || took > patience || ctx.Err() != nil {
			return stop{g.unit.Workload, took}
		}
		time.Sleep(between)
	}
}
