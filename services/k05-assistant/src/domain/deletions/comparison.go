// The comparison of everything that kept answers cite with K09.

package deletions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
)

const (
	// page is how many answers are looked through at a time.
	page = 500
	// share is how many originals and statements K09 is asked about at once.
	share = 1000
)

// errNotCompared is the fault until the first comparison is complete.
var errNotCompared = errors.New("since its start the unit has not compared yet what kept answers cite with K09")

// Quoting is a kept answer with everything that it cites.
type Quoting struct {
	Conversation, Answer wire.ID
	// Sources are the originals and statements. Withheld are those of them that K09 did not know last time.
	Sources, Withheld []wire.ID
}

// Decision returns because of which sources of an answer something is to be held back.
type Decision func(whole answers.Answer, before []wire.ID) ([]wire.ID, error)

// Standing is what K09 says about originals and statements. What is in neither list is in force.
type Standing struct {
	Lost    []Loss
	Unknown []wire.ID
}

// Withheld says how much is held back.
type Withheld struct{ Answers, Sources int }

// Citations are what kept answers cite.
type Citations interface {
	// Cited returns the next answers after one that cite something, in the order of their IDs. There is none
	// after the last one.
	Cited(ctx context.Context, after wire.ID, most int) ([]Quoting, error)
	// Note remembers what is gone.
	Note(ctx context.Context, gone ...Loss) error
	// Withhold holds back from now on what rests on the sources that decide returns, and gives out the rest.
	// decide gets the whole answer, and because of which sources something is held back now. Nobody else
	// changes either of them until Withhold ends. Nothing happens when the answer is not there any more. It is
	// ErrBusy when somebody else has the answer; Withhold does not wait for that.
	Withhold(ctx context.Context, conversation, answer wire.ID, decide Decision) error
	// Withheld returns how much is held back now.
	Withheld(ctx context.Context) (Withheld, error)
}

// Library is K09.
type Library interface {
	// Standing says what has become of these. An error means that nothing is known about any of them.
	Standing(ctx context.Context, cited []wire.ID) (Standing, error)
}

// Comparison asks K09 now and again about everything that kept answers cite. The deletion log and the events
// say most of it sooner; the comparison finds what they do not say, or what was lost while the unit, its
// database or K09 was away. What is gone goes with the next round of the cleaner. What K09 does not know is
// held back until K09 says something else about it.
type Comparison struct {
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time

	citations Citations
	library   Library
	proofs    Proofs
	passing   Passing
	pause     time.Duration
	// due is when the next comparison begins. The first one begins at once.
	due time.Time
	// delays are the answers that could not be changed, although everything around them works.
	delays delays

	mu      sync.Mutex
	hurried bool
	fault   error
	// withheld is how much is held back, and uncounted why nobody knows that for now.
	withheld  Withheld
	uncounted error
}

// NewComparison returns a comparison that begins again after a pause.
func NewComparison(
	citations Citations, library Library, proofs Proofs, passing Passing, pause time.Duration,
) *Comparison {
	return &Comparison{
		Now: time.Now, citations: citations, library: library, proofs: proofs, passing: passing, pause: pause,
		delays: delays{}, fault: errNotCompared,
	}
}

// Hurry makes the next comparison due at once, e.g. because K09 was restored.
func (c *Comparison) Hurry() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hurried = true
}

// Round compares when it is time to. One that breaks off is due again in the next round, from its beginning:
// what K09 has not answered about is not known to be in force. Answers that cannot be changed do not hold up
// the others; only they are tried again before the next comparison, each after its own pause.
func (c *Comparison) Round(ctx context.Context) error {
	c.mu.Lock()
	hurried := c.hurried
	c.hurried = false
	c.mu.Unlock()
	if hurried {
		c.due = time.Time{}
	}
	c.count(ctx)
	var err error
	if begun := c.Now(); begun.Before(c.due) {
		err = c.repeat(ctx, begun)
	} else if err = c.compare(ctx, begun); err == nil {
		c.due = begun.Add(c.pause)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fault = errors.Join(err, c.delays.fault(), c.uncounted)
	return c.fault
}

// count looks how much is held back now. A round does so at its beginning and after each page, because a
// comparison of many answers takes long.
func (c *Comparison) count(ctx context.Context) {
	withheld, err := c.citations.Withheld(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.uncounted = err; err == nil {
		c.withheld = withheld
	}
}

// Fault returns why the last comparison has not done everything, or nil. Until the first one is complete there is
// always a reason, also when a halt keeps it from beginning.
func (c *Comparison) Fault() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fault
}

// Missing says how much is held back because K09 lacks something, or nil.
func (c *Comparison) Missing() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.withheld.Answers == 0 {
		return nil
	}
	return fmt.Errorf("K09 does not know what kept answers cite: %d originals or statements in %d answers; "+
		"what rests on them is held back", c.withheld.Sources, c.withheld.Answers)
}

// compare looks through all answers.
func (c *Comparison) compare(ctx context.Context, begun time.Time) error {
	for after := wire.ID(""); ; {
		found, err := c.citations.Cited(ctx, after, page)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			c.delays.forget(begun)
			return nil
		}
		if err := c.bring(ctx, found, begun); err != nil {
			return err
		}
		after = found[len(found)-1].Answer
	}
}

// repeat tries the answers again that could not be changed and whose pause is over.
func (c *Comparison) repeat(ctx context.Context, begun time.Time) error {
	for some := range slices.Chunk(c.delays.due(begun), page) {
		if err := c.bring(ctx, some, begun); err != nil {
			return err
		}
	}
	return nil
}

// bring asks K09 about everything that some answers cite, notes what is gone, and holds back or gives back what
// has to be. An error means that it cannot go on with the others either.
func (c *Comparison) bring(ctx context.Context, found []Quoting, begun time.Time) error {
	now, err := c.look(ctx, found)
	if err != nil {
		return err
	}
	defer c.count(ctx)
	for _, each := range found {
		err := c.withhold(ctx, each, now)
		if err != nil && c.passing(err) {
			return err
		}
		c.delays.note(each, begun, err)
	}
	return nil
}

// look asks K09 about everything that some answers cite, and notes what is gone.
func (c *Comparison) look(ctx context.Context, found []Quoting) (view, error) {
	var cited []wire.ID
	for _, each := range found {
		cited = append(cited, each.Sources...)
	}
	slices.Sort(cited)
	now := view{map[wire.ID]bool{}, map[wire.ID]bool{}}
	for some := range slices.Chunk(slices.Compact(cited), share) {
		standing, err := c.library.Standing(ctx, some)
		if err != nil {
			return view{}, err
		}
		for _, each := range standing.Lost {
			now.lost[each.Source] = true
		}
		for _, each := range standing.Unknown {
			now.unknown[each] = true
		}
		if len(standing.Lost) == 0 {
			continue
		}
		if err := c.citations.Note(ctx, standing.Lost...); err != nil {
			return view{}, err
		}
	}
	return now, nil
}
