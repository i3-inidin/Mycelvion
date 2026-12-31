// The comparison of everything that kept answers cite with K09.

package deletions

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// page is how many answers are looked through at a time.
	page = 500
	// share is how many originals and statements K09 is asked about at once.
	share = 1000
)

// Citations are what kept answers cite.
type Citations interface {
	// Cited returns what the next answers after one cite, each once, and the last of these answers. It is
	// empty when there is none after the given one.
	Cited(ctx context.Context, after wire.ID, most int) (cited []wire.ID, last wire.ID, err error)
	// Note remembers what is gone.
	Note(ctx context.Context, gone ...Loss) error
}

// Library is K09.
type Library interface {
	// Lost returns what of these nobody can cite any more. An error means that nothing is known about any
	// of them.
	Lost(ctx context.Context, cited []wire.ID) ([]Loss, error)
}

// Comparison asks K09 now and again about everything that kept answers cite. The deletion log and the events
// say most of it sooner; the comparison finds what they do not say, or what was lost while the unit, its
// database or K09 was away. What it finds goes with the next round of the cleaner.
type Comparison struct {
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time

	citations Citations
	library   Library
	pause     time.Duration
	// due is when the next comparison begins. The first one begins at once.
	due time.Time

	mu    sync.Mutex
	fault error
}

// NewComparison returns a comparison that begins again after a pause.
func NewComparison(citations Citations, library Library, pause time.Duration) *Comparison {
	return &Comparison{Now: time.Now, citations: citations, library: library, pause: pause}
}

// Round compares when it is time to. One that fails is due again in the next round, from its beginning:
// what K09 has not answered about is not known to be in force.
func (c *Comparison) Round(ctx context.Context) error {
	begun := c.Now()
	if begun.Before(c.due) {
		return nil
	}
	err := c.compare(ctx)
	if err == nil {
		c.due = begun.Add(c.pause)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fault = err
	return err
}

// Fault returns why the last comparison has not looked at everything, or nil.
func (c *Comparison) Fault() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fault
}

// compare looks through all answers.
func (c *Comparison) compare(ctx context.Context) error {
	for after := wire.ID(""); ; {
		cited, last, err := c.citations.Cited(ctx, after, page)
		if err != nil || last == "" {
			return err
		}
		for some := range slices.Chunk(cited, share) {
			lost, err := c.library.Lost(ctx, some)
			if err != nil {
				return err
			}
			if len(lost) == 0 {
				continue
			}
			if err := c.citations.Note(ctx, lost...); err != nil {
				return err
			}
		}
		after = last
	}
}
