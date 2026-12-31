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
	// again is the first pause before answers that could not be changed are tried again. It doubles each time.
	again = time.Minute
)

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
	// changes either of them until Withhold ends. Nothing happens when the answer is not there any more.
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
	due   time.Time
	stuck stuck

	mu       sync.Mutex
	hurried  bool
	fault    error
	withheld Withheld
}

// stuck are the answers that could not be changed, although everything around them works.
type stuck struct {
	answers []Quoting
	// due is when they are tried again, and pause the time from the last attempt until then.
	due   time.Time
	pause time.Duration
	// fault says how many there are, and why the first one could not be changed.
	fault error
}

// NewComparison returns a comparison that begins again after a pause.
func NewComparison(
	citations Citations, library Library, proofs Proofs, passing Passing, pause time.Duration,
) *Comparison {
	return &Comparison{
		Now: time.Now, citations: citations, library: library, proofs: proofs, passing: passing, pause: pause,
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
// the others; only they are tried again before the next comparison.
func (c *Comparison) Round(ctx context.Context) error {
	c.mu.Lock()
	hurried := c.hurried
	c.hurried = false
	c.mu.Unlock()
	if hurried {
		c.due = time.Time{}
	}
	var err error
	switch begun := c.Now(); {
	case !begun.Before(c.due):
		if err = c.compare(ctx, begun); err == nil {
			c.due = begun.Add(c.pause)
		}
	case len(c.stuck.answers) > 0 && !begun.Before(c.stuck.due):
		err = c.repeat(ctx, begun)
	}
	withheld, uncounted := c.citations.Withheld(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if uncounted == nil {
		c.withheld = withheld
	}
	c.fault = errors.Join(err, c.stuck.fault, uncounted)
	return c.fault
}

// Fault returns why the last comparison has not done everything, or nil.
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
	var failed failures
	for after := wire.ID(""); ; {
		found, err := c.citations.Cited(ctx, after, page)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			c.settle(begun, failed)
			return nil
		}
		if err := c.bring(ctx, found, &failed); err != nil {
			return err
		}
		after = found[len(found)-1].Answer
	}
}

// repeat tries the answers again that could not be changed.
func (c *Comparison) repeat(ctx context.Context, begun time.Time) error {
	var failed failures
	for some := range slices.Chunk(c.stuck.answers, page) {
		if err := c.bring(ctx, some, &failed); err != nil {
			return err
		}
	}
	c.settle(begun, failed)
	return nil
}

// failures are answers that could not be changed, and why it was so with the first one.
type failures struct {
	answers []Quoting
	first   error
}

// settle keeps the answers that could not be changed for another attempt. The pause before it grows as long as
// there are any.
func (c *Comparison) settle(begun time.Time, failed failures) {
	if len(failed.answers) == 0 {
		c.stuck = stuck{}
		return
	}
	pause := min(max(again, 2*c.stuck.pause), c.pause)
	c.stuck = stuck{
		answers: failed.answers, due: begun.Add(pause), pause: pause,
		fault: fmt.Errorf("%d kept answers cannot be changed, the first one because of this: %w",
			len(failed.answers), failed.first),
	}
}

// bring asks K09 about everything that some answers cite, notes what is gone, and holds back or gives back what
// has to be. An error means that it cannot go on with the others either.
func (c *Comparison) bring(ctx context.Context, found []Quoting, failed *failures) error {
	now, err := c.look(ctx, found)
	if err != nil {
		return err
	}
	for _, each := range found {
		err := c.withhold(ctx, each, now)
		if err == nil {
			continue
		}
		if c.passing(err) {
			return err
		}
		if failed.answers = append(failed.answers, each); failed.first == nil {
			failed.first = err
		}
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
