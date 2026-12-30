// Reading beside the writer (K13 LLD 5.1). Readers see only what is confirmed, also during a halt. One
// that finds something wrong tells the writer, which takes nothing more until it is right again
// (section 7).

package chain

import (
	"context"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// sectionSize bounds what is read from the log at once, pageBytes what one search returns: the
	// entries of one answer together have at most this size, unless a single one is larger.
	sectionSize = 256
	pageBytes   = 8 << 20
)

// ErrNotFound is returned for an entry or a size that the chain does not have.
var ErrNotFound = errors.New("the chain does not have it")

// Query selects entries. An empty field does not restrict them.
type Query struct {
	Source string
	Run    wire.ID
	Type   string
	Area   wire.Area
	// From and To bound the time of acceptance; an entry accepted at To is not selected.
	From, To wire.Timestamp
	// First is the lowest sequence number, Limit the highest number of entries.
	First, Limit uint64
}

// Entry returns an entry.
func (c *Chain) Entry(ctx context.Context, sequence uint64) (Placed, error) {
	size, err := c.confirmed()
	if err != nil {
		return Placed{}, err
	}
	if sequence >= size {
		return Placed{}, ErrNotFound
	}
	found, err := c.read(ctx, Section{sequence, 1})
	if err != nil {
		return Placed{}, c.trouble(err)
	}
	return found[0], nil
}

// Search returns the entries that a query selects, in their order, and whether there are more.
func (c *Chain) Search(ctx context.Context, query Query) (found []Placed, more bool, err error) {
	size, err := c.confirmed()
	if err != nil || query.First >= size {
		return nil, false, err
	}
	limit := query.Limit
	query.Limit++ // the one too many shows that there are more
	places, err := c.index.Search(ctx, size, query)
	if err != nil {
		return nil, false, c.trouble(err)
	}
	if uint64(len(places)) > limit {
		places, more = places[:limit], true
	}
	sequences := make([]uint64, len(places))
	for index, place := range places {
		sequences[index] = place.Sequence
	}
	volume := 0
	for _, part := range sections(sequences) {
		placed, err := c.read(ctx, part)
		if err != nil {
			return nil, false, c.trouble(err)
		}
		for _, each := range placed {
			if each.Leaf != places[len(found)].Leaf {
				return nil, false, c.trouble(c.differs(each.Sequence))
			}
			if volume += len(each.Content); volume > pageBytes && len(found) > 0 {
				return found, true, nil
			}
			found = append(found, each)
		}
	}
	return found, more, nil
}

// sections returns the runs of neighbours in sorted sequence numbers. Neighbours are read together,
// because the log keeps them in one file.
func sections(sequences []uint64) []Section {
	var found []Section
	for _, sequence := range sequences {
		if last := len(found) - 1; last >= 0 && found[last].Count < sectionSize &&
			found[last].First+found[last].Count == sequence {
			found[last].Count++
			continue
		}
		found = append(found, Section{sequence, 1})
	}
	return found
}

// differs returns the doubt about an entry that log and index do not have in common.
func (c *Chain) differs(sequence uint64) error {
	err := fmt.Errorf("entry %d differs in log and index: %w", sequence, ErrContradiction)
	return doubted(err, func(ctx context.Context) error {
		_, err := c.common(ctx, sequence+1)
		return err
	})
}

// Tree returns the size and the root of the tree over all confirmed entries.
func (c *Chain) Tree(ctx context.Context) (uint64, wire.Hash, error) {
	size, err := c.confirmed()
	if err != nil {
		return 0, "", err
	}
	root, err := c.tree.Root(ctx, size)
	if err != nil {
		return 0, "", c.trouble(doubted(err, func(ctx context.Context) error {
			_, err := c.tree.Root(ctx, size)
			return err
		}))
	}
	return size, root, nil
}

// Inclusion returns the proof that an entry is in the tree when it had a size.
func (c *Chain) Inclusion(ctx context.Context, sequence, of uint64) ([]wire.Hash, error) {
	return c.proof(ctx, of, sequence < of, func(ctx context.Context) ([]wire.Hash, error) {
		return c.tree.Inclusion(ctx, sequence, of)
	})
}

// Consistency returns the proof that the tree of one size contains that of a smaller one.
func (c *Chain) Consistency(ctx context.Context, from, to uint64) ([]wire.Hash, error) {
	return c.proof(ctx, to, 0 < from && from <= to, func(ctx context.Context) ([]wire.Hash, error) {
		return c.tree.Consistency(ctx, from, to)
	})
}

// proof makes a proof about the tree of a size, if there was such a tree and the question fits it.
func (c *Chain) proof(
	ctx context.Context, of uint64, fits bool, prove func(ctx context.Context) ([]wire.Hash, error),
) ([]wire.Hash, error) {
	size, err := c.confirmed()
	if err != nil {
		return nil, err
	}
	if !fits || of > size {
		return nil, ErrNotFound
	}
	hashes, err := prove(ctx)
	if err != nil {
		return nil, c.trouble(doubted(err, func(ctx context.Context) error {
			_, err := prove(ctx)
			return err
		}))
	}
	return hashes, nil
}

// confirmed returns the number of confirmed entries. Before the writer has compared index and log for
// the first time nobody knows it.
func (c *Chain) confirmed() (uint64, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.head.Leaf == "" {
		return 0, c.halt
	}
	return c.head.Size, nil
}

// trouble returns the error of a reader and tells the writer what it has to look at.
func (c *Chain) trouble(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, ErrContradiction) || errors.Is(err, ErrIncomplete) {
		select {
		case c.doubts <- err:
		default: // the writer has not even looked at the one before
		}
	}
	return haltFor(err)
}
