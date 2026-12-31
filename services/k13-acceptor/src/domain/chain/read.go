// Reading beside the writer (K13 LLD 5.1). Every question is about one epoch. Readers see only what is
// confirmed, also during a halt. One that finds something wrong tells the writer, which takes nothing more
// until it is right again (section 7).

package chain

import (
	"context"
	"errors"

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
	// Component is the source of the unit whose name is the number of a component. It selects what all units of
	// the component have written, e.g. k09 and k09-ingest.
	Component string
	Run       wire.ID
	Type      string
	Area      wire.Area
	// From and To bound the time of acceptance; an entry accepted at To is not selected.
	From, To wire.Timestamp
	// First is the lowest sequence number, Limit the highest number of entries.
	First, Limit uint64
}

// Entry returns an entry of an epoch.
func (c *Chain) Entry(ctx context.Context, number, sequence uint64) (Placed, error) {
	in, err := c.find(number)
	if err != nil {
		return Placed{}, err
	}
	if sequence >= in.size {
		return Placed{}, ErrNotFound
	}
	found, err := in.read(ctx, Section{sequence, 1})
	if err != nil {
		return Placed{}, c.trouble(err)
	}
	return found[0], nil
}

// Search returns the entries of an epoch that a query selects, in their order, and whether there are more.
func (c *Chain) Search(ctx context.Context, number uint64, query Query) (found []Placed, more bool, err error) {
	in, err := c.find(number)
	if err != nil {
		return nil, false, err
	}
	found, more, err = in.search(ctx, query)
	if err != nil {
		return nil, false, c.trouble(err)
	}
	return found, more, nil
}

// search returns the entries that a query selects, in their order, and whether there are more.
func (e confirmed) search(ctx context.Context, query Query) (found []Placed, more bool, err error) {
	if query.First >= e.size {
		return nil, false, nil
	}
	limit := query.Limit
	query.Limit++ // the one too many shows that there are more
	sequences, err := e.index.Search(ctx, e.size, query)
	if err != nil {
		return nil, false, err
	}
	if uint64(len(sequences)) > limit {
		sequences, more = sequences[:limit], true
	}
	found, whole, err := e.page(ctx, sequences)
	if err != nil {
		return nil, false, err
	}
	// The index has answered with its rows, so a changed one could show an entry to the wrong reader.
	return found, more || !whole, e.agree(ctx, found)
}

// page reads entries until a page is full, and reports whether it has all of them.
func (e epoch) page(ctx context.Context, sequences []uint64) (found []Placed, whole bool, err error) {
	volume := 0
	for _, part := range sections(sequences) {
		placed, err := e.read(ctx, part)
		if err != nil {
			return nil, false, err
		}
		for _, each := range placed {
			if volume += len(each.Content); volume > pageBytes && len(found) > 0 {
				return found, false, nil
			}
			found = append(found, each)
		}
	}
	return found, true, nil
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

// Tree returns the tree over all confirmed entries of the epoch that takes entries.
func (c *Chain) Tree(ctx context.Context) (Signed, error) {
	all, err := c.epochs()
	if err != nil {
		return Signed{}, err
	}
	in := all[0]
	root, err := in.record.Root(ctx, in.size)
	if err != nil {
		return Signed{}, c.trouble(doubted(err, Spot{in.number, ofRoot, in.size, 0}))
	}
	return Signed{in.number, in.size, root}, nil
}

// Inclusion returns the proof that an entry of an epoch is in its tree when that had a size.
func (c *Chain) Inclusion(ctx context.Context, number, sequence, of uint64) ([]wire.Hash, error) {
	return c.proof(ctx, Spot{number, ofInclusion, sequence, of}, sequence < of)
}

// Consistency returns the proof that the tree of an epoch at one size contains that at a smaller one.
func (c *Chain) Consistency(ctx context.Context, number, from, to uint64) ([]wire.Hash, error) {
	return c.proof(ctx, Spot{number, ofConsistency, from, to}, 0 < from && from <= to)
}

// proof returns the proof that a spot is about, if its numbers fit and there was a tree of that size.
func (c *Chain) proof(ctx context.Context, at Spot, fits bool) ([]wire.Hash, error) {
	in, err := c.find(at.Epoch)
	if err != nil {
		return nil, err
	}
	if !fits || at.Second > in.size {
		return nil, ErrNotFound
	}
	hashes, err := in.prove(ctx, at)
	if err != nil {
		return nil, c.trouble(err)
	}
	return hashes, nil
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
