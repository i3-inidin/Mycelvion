// What was found wrong, and how the chain gets over it (K13 LLD 3.3 and 7). The spot is looked at again
// until it is right. The index remembers it, so a restart does not end the halt.

package chain

import (
	"context"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Kind says what a spot is about.
type Kind string

// The kinds of spots.
const (
	// ofEntries is about entries: the first one and their number.
	ofEntries Kind = "entries"
	// ofRoot is about the root of the tree when it had a number of entries.
	ofRoot Kind = "root"
	// ofInclusion is about the proof for an entry in the tree of a size, ofConsistency about that
	// between two sizes.
	ofInclusion   Kind = "inclusion"
	ofConsistency Kind = "consistency"
)

// Spot is a place of the chain that can be looked at again.
type Spot struct {
	Epoch         uint64
	Kind          Kind
	First, Second uint64
}

// within returns the part of a spot that is about the first entries, up to a number, and whether there is any.
func (s Spot) within(size uint64) (Spot, bool) {
	switch s.Kind {
	case ofEntries:
		if s.First >= size {
			return s, false
		}
		s.Second = min(s.Second, size-s.First)
		return s, true
	case ofRoot:
		return s, s.First <= size
	case ofInclusion, ofConsistency:
		return s, s.Second <= size
	default:
		return s, true
	}
}

// doubt is a contradiction together with the spot where it was found.
type doubt struct {
	error
	at Spot
}

// Unwrap returns the contradiction.
func (d *doubt) Unwrap() error {
	return d.error
}

// doubted returns a contradiction as a doubt and every other error as it is.
func doubted(err error, at Spot) error {
	if errors.Is(err, ErrContradiction) {
		return &doubt{err, at}
	}
	return err
}

// suspected keeps the spot of a doubt until settle finds nothing wrong there.
func (c *Chain) suspected(err error) {
	if found, isDoubt := errors.AsType[*doubt](err); isDoubt && c.suspect == nil {
		c.suspect = &found.at
	}
}

// note lets the index remember the suspect, so that a restart does not end the halt. It does so also when
// the unit is ending.
func (c *Chain) note(ctx context.Context) error {
	if c.suspect == nil || c.noted {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stepLimit)
	defer cancel()
	if err := c.index.Remember(ctx, c.suspect); err != nil {
		return err
	}
	c.noted = true
	c.log.Warn("a restart does not end this halt", "kind", string(c.suspect.Kind))
	return nil
}

// recall takes over what the process before this one has found wrong.
func (c *Chain) recall(ctx context.Context) error {
	if c.recalled {
		return nil
	}
	at, err := c.index.Remembered(ctx)
	if err != nil {
		return err
	}
	c.suspect, c.noted, c.recalled = at, at != nil, true
	return nil
}

// settle looks again at everything that was found wrong. Readers may have found more since the chain
// stopped. The error wraps ErrIncomplete when the index has to be filled first.
func (c *Chain) settle(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()
	for {
		if c.suspect == nil {
			select {
			case err := <-c.doubts:
				c.suspected(err)
				continue
			default:
				return nil
			}
		}
		err := c.revisit(ctx, *c.suspect)
		if errors.Is(err, ErrContradiction) {
			return errors.Join(err, c.note(ctx))
		}
		if err == nil {
			err = c.index.Remember(ctx, nil)
		}
		if err != nil {
			return err
		}
		c.suspect, c.noted = nil, false
	}
}

// revisit returns nil when nothing is wrong at a spot any more. That is so as well when the spot is about
// entries that were lost, because the epoch after them says so in its first entry.
func (c *Chain) revisit(ctx context.Context, at Spot) error {
	if at.Epoch == c.number {
		return c.look(ctx, at)
	}
	for _, each := range c.past {
		if each.number == at.Epoch {
			part, left := at.within(each.size)
			if !left {
				return nil
			}
			return each.look(ctx, part)
		}
	}
	return fmt.Errorf("something was found wrong in epoch %d, which is not there: %w", at.Epoch, ErrContradiction)
}

// look looks at a spot of the epoch and returns nil when nothing is wrong there.
func (e epoch) look(ctx context.Context, at Spot) error {
	switch at.Kind {
	case ofEntries:
		return e.inspect(ctx, Section{at.First, at.Second})
	case ofRoot:
		_, err := e.record.Root(ctx, at.First)
		return doubted(err, at)
	case ofInclusion, ofConsistency:
		_, err := e.prove(ctx, at)
		return err
	default:
		return fmt.Errorf("a newer version has found something wrong of the kind %q", at.Kind)
	}
}

// inspect compares a section of the log with the tree and with the index.
func (e epoch) inspect(ctx context.Context, part Section) error {
	placed, err := e.read(ctx, part)
	if err != nil {
		return err
	}
	return e.agree(ctx, placed)
}

// agree returns nil when the index says the same about entries of the log.
func (e epoch) agree(ctx context.Context, placed []Placed) error {
	if len(placed) == 0 {
		return nil
	}
	sequence, differs, err := e.index.Differs(ctx, placed)
	if err != nil || !differs {
		return err
	}
	err = fmt.Errorf("entry %d differs in log and index: %w", sequence, ErrContradiction)
	return doubted(err, Spot{e.number, ofEntries, sequence, 1})
}

// prove returns the proof that a spot is about.
func (e epoch) prove(ctx context.Context, at Spot) (hashes []wire.Hash, err error) {
	if at.Kind == ofInclusion {
		hashes, err = e.record.Inclusion(ctx, at.First, at.Second)
	} else {
		hashes, err = e.record.Consistency(ctx, at.First, at.Second)
	}
	return hashes, doubted(err, at)
}
