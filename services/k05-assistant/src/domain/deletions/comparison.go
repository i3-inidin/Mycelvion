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

// Quoting is a kept answer with everything that it cites.
type Quoting struct {
	Conversation, Answer wire.ID
	// Sources are the originals and statements. Withheld are those of them that K09 did not know last time.
	Sources, Withheld []wire.ID
}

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
	// Withhold holds back from now on what rests on these sources of an answer, and gives out the rest of it.
	// Before that, prove gets the whole answer. Nothing happens when the answer is not there any more.
	Withhold(ctx context.Context, which Quoting, sources []wire.ID, prove func(answers.Answer) error) error
	// Withheld returns how much is held back now.
	Withheld(ctx context.Context) (Withheld, error)
}

// Library is K09.
type Library interface {
	// Standing says what has become of these. An error means that nothing is known about any of them.
	Standing(ctx context.Context, cited []wire.ID) (Standing, error)
}

// Proofs are the entries about claims that are held back, in the evidence chain (K13).
type Proofs interface {
	// ClaimsWithheld writes that claims of a conversation are held back because of these sources.
	ClaimsWithheld(ctx context.Context, conversation wire.ID, sources []wire.ID, claims int) error
	// ClaimsGivenBack writes that they are given out again.
	ClaimsGivenBack(ctx context.Context, conversation wire.ID, sources []wire.ID, claims int) error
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
	pause     time.Duration
	// due is when the next comparison begins. The first one begins at once.
	due time.Time

	mu       sync.Mutex
	fault    error
	withheld Withheld
}

// NewComparison returns a comparison that begins again after a pause.
func NewComparison(citations Citations, library Library, proofs Proofs, pause time.Duration) *Comparison {
	return &Comparison{Now: time.Now, citations: citations, library: library, proofs: proofs, pause: pause}
}

// Round compares when it is time to. One that fails is due again in the next round, from its beginning:
// what K09 has not answered about is not known to be in force.
func (c *Comparison) Round(ctx context.Context) error {
	var err error
	if begun := c.Now(); !begun.Before(c.due) {
		if err = c.compare(ctx); err == nil {
			c.due = begun.Add(c.pause)
		}
	}
	withheld, uncounted := c.citations.Withheld(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if uncounted == nil {
		c.withheld = withheld
	}
	c.fault = errors.Join(err, uncounted)
	return c.fault
}

// Fault returns why the last comparison has not looked at everything, or nil.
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

// compare looks through all answers. One that cannot be changed does not hold up the others.
func (c *Comparison) compare(ctx context.Context) error {
	var faults []error
	for after := wire.ID(""); ; {
		found, err := c.citations.Cited(ctx, after, page)
		if err != nil || len(found) == 0 {
			return errors.Join(append(faults, err)...)
		}
		now, err := c.look(ctx, found)
		if err != nil {
			return errors.Join(append(faults, err)...)
		}
		for _, each := range found {
			after = each.Answer
			if err := c.withhold(ctx, each, now); err != nil {
				faults = append(faults, err)
			}
			if len(faults) > patience {
				return errors.Join(faults...)
			}
		}
	}
}

// view is what K09 has said about everything that some answers cite.
type view struct{ lost, unknown map[wire.ID]bool }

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

// withhold holds back what rests on sources that K09 does not know, and gives back what rests on those that it
// knows again. What was held back and is gone now stays so until the cleaner takes it out.
func (c *Comparison) withhold(ctx context.Context, which Quoting, now view) error {
	var next, added, back []wire.ID
	for _, source := range which.Sources {
		was := slices.Contains(which.Withheld, source)
		stays := now.unknown[source] || was && now.lost[source]
		if stays {
			next = append(next, source)
		}
		if stays && !was {
			added = append(added, source)
		}
		if was && !stays {
			back = append(back, source)
		}
	}
	if len(added)+len(back) == 0 {
		return nil
	}
	return c.citations.Withhold(ctx, which, next, func(answer answers.Answer) error {
		without := func(sources []wire.ID) int { return answer.Withhold(sources).WithheldClaims }
		most := without(slices.Concat(which.Withheld, added))
		if len(added) > 0 {
			held := most - without(which.Withheld)
			if err := c.proofs.ClaimsWithheld(ctx, which.Conversation, added, held); err != nil {
				return err
			}
		}
		if len(back) == 0 {
			return nil
		}
		return c.proofs.ClaimsGivenBack(ctx, which.Conversation, back, most-without(next))
	})
}
