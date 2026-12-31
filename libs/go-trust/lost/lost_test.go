// Tests of the search for what has no end.

package lost_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/lost"
)

const patience = 10 * time.Minute

// begin is the time until which the store knows that everything has its end.
var begin = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

var errFault = errors.New("out of order")

// after returns the time so many minutes after the beginning.
func after(minutes int) time.Time { return begin.Add(time.Duration(minutes) * time.Minute) }

// entry is a beginning, or an end when it names the beginning in ends.
type entry struct {
	place, ends string
	written     time.Time
}

// chain is an evidence chain and the store beside it.
type chain struct {
	t       *testing.T
	entries []entry
	// closed has the beginnings whose end was written here.
	closed       []string
	settled, now time.Time
	// faults are for the end of the beginning that they name, or for the part with this name.
	faults map[string]error
	// meanwhile happens once, after a round has read the chain. Reads counts the rounds that did.
	meanwhile func()
	reads     int
}

func (c *chain) Settled(context.Context) (time.Time, time.Time, error) {
	return c.settled, c.now, c.faults["settled"]
}

func (c *chain) Settle(_ context.Context, until time.Time) error {
	if err := c.faults["settle"]; err != nil {
		return err
	}
	if until.After(c.settled) {
		c.settled = until
	}
	return nil
}

func (c *chain) Reset(_ context.Context, until time.Time) error {
	if err := c.faults["reset"]; err != nil {
		return err
	}
	if until.Before(c.settled) {
		c.settled = until
	}
	return nil
}

func (c *chain) Read(
	_ context.Context, since time.Time, begun func(lost.Beginning[string]), ended func(place string),
) (newest time.Time, err error) {
	c.reads++
	for _, each := range c.entries {
		switch {
		case each.written.Before(since):
		case each.ends != "":
			ended(each.ends)
		default:
			if each.written.After(newest) {
				newest = each.written
			}
			begun(lost.Beginning[string]{Place: each.place, Written: each.written, Fields: "about " + each.place})
		}
	}
	if happens := c.meanwhile; happens != nil {
		c.meanwhile = nil
		happens()
	}
	return newest, c.faults["entries"]
}

// Close takes the same end several times, as K13 does, and no other one.
func (c *chain) Close(_ context.Context, beginning lost.Beginning[string]) error {
	if err := c.faults[beginning.Place]; err != nil {
		return err
	}
	if beginning.Fields != "about "+beginning.Place {
		c.t.Errorf("the beginning is %+v", beginning)
	}
	switch {
	case slices.Contains(c.closed, beginning.Place):
	case slices.ContainsFunc(c.entries, func(each entry) bool { return each.ends == beginning.Place }):
		return c.taken()
	default:
		c.closed = append(c.closed, beginning.Place)
		c.entries = append(c.entries, entry{ends: beginning.Place, written: c.now})
	}
	return nil
}

// taken is the error of a call to K13 whose key had another entry before.
func (c *chain) taken() error {
	refusal := servicetest.Catalogue(c.t, "k13").New("conflict.idempotency")
	return servicetest.Catalogue(c.t, "k05").New("internal.unexpected", problem.WithCause(refusal))
}

// begun returns a chain with four beginnings, 10 to 13 minutes after the settled time. "b" has its end. So many
// minutes after the settled time are old enough now.
func begun(t *testing.T, old int) *chain {
	made := &chain{t: t, settled: begin, faults: map[string]error{}}
	made.entries = []entry{
		{place: "a", written: after(10)}, {place: "b", written: after(11)}, {ends: "b", written: after(11)},
		{place: "c", written: after(12)}, {place: "d", written: after(13)},
	}
	made.look(old)
	return made
}

// look lets the time pass until so many minutes after the first settled time are old enough.
func (c *chain) look(old int) { c.now = after(old).Add(patience) }

func (c *chain) finder() *lost.Finder[string] { return lost.New(c, c, patience) }

// round runs a round and returns the places it has closed, and those that had an end.
func (c *chain) round() (closed, taken []string, err error) {
	found, err := c.finder().Round(context.Background())
	return places(found.Closed), places(found.Taken), err
}

func places(found []lost.Beginning[string]) (names []string) {
	for _, each := range found {
		names = append(names, each.Place)
	}
	return names
}

func TestOnlyWhatIsOldAndHasNoEndIsLost(t *testing.T) {
	made := begun(t, 0)
	for _, each := range []struct {
		old     int
		closed  []string
		reads   int
		settled time.Time
	}{
		// Another instance has just looked.
		{2, nil, 0, begin},
		// Somebody could still work on the first one.
		{10, nil, 1, after(10)},
		{13, []string{"a", "c"}, 2, after(13)},
		// The last one is also the newest.
		{17, []string{"d"}, 3, after(13)},
		{60, nil, 4, after(13)},
	} {
		made.look(each.old)
		closed, taken, err := made.round()
		if err != nil || !slices.Equal(closed, each.closed) || taken != nil {
			t.Errorf("after %d minutes %v are lost, %v have an end, %v", each.old, closed, taken, err)
		}
		if made.reads != each.reads || !made.settled.Equal(each.settled) {
			t.Errorf("after %d minutes: %d reads, settled until %s", each.old, made.reads, made.settled)
		}
	}
}

func TestAnEmptyChainSettlesNothing(t *testing.T) {
	made := begun(t, 60)
	made.entries = nil
	if closed, _, err := made.round(); err != nil || closed != nil || !made.settled.Equal(begin) {
		t.Errorf("%v are lost, %v, settled until %s", closed, err, made.settled)
	}
}

func TestTwoInstancesWriteOneEnd(t *testing.T) {
	made := begun(t, 60)
	made.meanwhile = func() {
		if closed, _, err := made.round(); err != nil || len(closed) != 3 {
			t.Errorf("the other instance closes %v, %v", closed, err)
		}
	}
	if _, taken, err := made.round(); err != nil || taken != nil {
		t.Errorf("%v have another end, %v", taken, err)
	}
	if !slices.Equal(made.closed, []string{"a", "c", "d"}) {
		t.Errorf("closed: %v", made.closed)
	}
}

// An instance that stood still for longer than the patience writes the true end after all. That one counts.
func TestAnEndThatComesMeanwhileCounts(t *testing.T) {
	made := begun(t, 60)
	made.meanwhile = func() { made.entries = append(made.entries, entry{ends: "c", written: made.now}) }
	closed, taken, err := made.round()
	if err != nil || !slices.Equal(closed, []string{"a", "d"}) || !slices.Equal(taken, []string{"c"}) {
		t.Errorf("closed %v, with an end %v, %v", closed, taken, err)
	}
}

// The clock of K13 was set back, so the end of the first one has a time from which on nobody reads any more.
func TestAnEndThatNobodySeesStopsNothing(t *testing.T) {
	made := begun(t, 60)
	made.entries = append(made.entries, entry{ends: "a", written: begin.Add(-time.Second)})
	finder := made.finder()
	found, err := finder.Round(t.Context())
	if err != nil || finder.Fault() != nil || !slices.Equal(places(found.Taken), []string{"a"}) ||
		!slices.Equal(places(found.Closed), []string{"c", "d"}) || !made.settled.Equal(after(13)) {
		t.Errorf("found %+v, %v, settled until %s", found, err, made.settled)
	}
	made.look(90)
	if closed, taken, err := made.round(); err != nil || closed != nil || taken != nil {
		t.Errorf("the next round finds %v and %v, %v", closed, taken, err)
	}
}

// What a round has not done, the next one does, and nothing twice. Until then the unit says why.
func TestARoundThatFailsIsRepeated(t *testing.T) {
	all := []string{"a", "c", "d"}
	for fault, before := range map[string][]string{
		"settled": nil, "entries": nil, "a": {"c", "d"}, "c": {"a", "d"}, "settle": all,
	} {
		made := begun(t, 60)
		made.faults[fault] = errFault
		finder := made.finder()
		_, err := finder.Round(t.Context())
		if !errors.Is(err, errFault) || !errors.Is(finder.Fault(), errFault) || !made.settled.Equal(begin) {
			t.Errorf("with a fault in %q the round ends with %v, settled until %s", fault, err, made.settled)
		}
		if !slices.Equal(made.closed, before) {
			t.Errorf("with a fault in %q closed are %v", fault, made.closed)
		}
		delete(made.faults, fault)
		if _, err := finder.Round(t.Context()); err != nil || finder.Fault() != nil {
			t.Errorf("after a fault in %q the round ends with %v", fault, err)
		}
		if slices.Sort(made.closed); !slices.Equal(made.closed, all) {
			t.Errorf("after a fault in %q closed are %v", fault, made.closed)
		}
	}
}

// A halt begins while a round has still something to close.
func TestARoundThatIsStoppedSettlesNothing(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	made := begun(t, 60)
	made.meanwhile = stop
	_, err := made.finder().Round(ctx)
	if !errors.Is(err, context.Canceled) || made.closed != nil || !made.settled.Equal(begin) {
		t.Errorf("closed %v, %v, settled until %s", made.closed, err, made.settled)
	}
}

// The newest beginning has an end that nobody sees, and nothing new comes. The unit says so once.
func TestAnEndThatNobodySeesIsToldOnce(t *testing.T) {
	made := begun(t, 60)
	made.entries = append(made.entries, entry{ends: "d", written: begin.Add(-time.Second)})
	finder := made.finder()
	for _, want := range [][]string{{"d"}, nil} {
		found, err := finder.Round(t.Context())
		if err != nil || !slices.Equal(places(found.Taken), want) {
			t.Errorf("taken %v, %v", places(found.Taken), err)
		}
		made.look(90)
	}
}
