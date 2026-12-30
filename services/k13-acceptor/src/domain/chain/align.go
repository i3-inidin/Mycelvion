// How the chain finds out after a start or a failure whether it can go on: with the log that was signed
// last, and with an index that says the same (K13 LLD 3.1, 4.1 and 6.1).

package chain

import (
	"context"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// restoreSize is the number of entries that go back into the index at once.
const restoreSize = 1000

// align returns the head from which the chain goes on.
//
// Nothing is written before it is clear that the log is the right one. A round goes to the index first.
// So the index may be ahead of the log by the last round, and that round is finished with the content
// the index still has. An index that is behind was restored or created anew, and gets the entries from
// the log. Everything else is a contradiction: entries that were confirmed are missing, or were replaced.
func (c *Chain) align(ctx context.Context) (Head, error) {
	step, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()
	size, err := c.tree.Size(step)
	if err != nil {
		return Head{}, err
	}
	if c.suspect != nil {
		if err := c.suspect(step); err != nil {
			return Head{}, err
		}
		c.suspect = nil
	}
	if err := c.identify(step, size); err != nil {
		return Head{}, err
	}
	indexed, err := c.index.Size(step)
	if err != nil {
		return Head{}, err
	}
	head, err := c.common(step, min(size, indexed))
	if err != nil {
		return Head{}, err
	}
	if indexed > size {
		return c.finish(step, head, indexed)
	}
	return c.catchUp(ctx, head, size)
}

// identify compares the log with the tree that was signed last. A log that does not contain that tree was
// changed or comes from an older backup, and an entry in the place of a lost one would contradict what
// others hold in their hands. Once is enough: as long as the process runs, the tree has to prove that it
// contains the one seen before.
func (c *Chain) identify(ctx context.Context, size uint64) error {
	if c.identified {
		return nil
	}
	last, err := c.checkpoints.Latest(ctx)
	switch {
	case errors.Is(err, ErrUnsigned):
		c.log.Info("there is no checkpoint to compare the log with", "entries", size)
		c.identified = true
		return nil
	case err != nil:
		return fmt.Errorf("the log cannot be compared with the last checkpoint: %w", err)
	case last.Epoch != c.epoch:
		return fmt.Errorf("the log is that of epoch %d, the last checkpoint is about epoch %d: %w",
			c.epoch, last.Epoch, ErrContradiction)
	case last.Size > size:
		return fmt.Errorf("the log has %d entries, the last checkpoint is about %d: %w",
			size, last.Size, ErrContradiction)
	}
	root, err := c.tree.Root(ctx, last.Size)
	if err != nil {
		return err
	}
	if root != last.Root {
		return fmt.Errorf("the first %d entries of the log are not those of the last checkpoint: %w",
			last.Size, ErrContradiction)
	}
	c.log.Info("the log contains the tree of the last checkpoint", "entries", last.Size)
	c.identified = true
	return nil
}

// check looks at index and log. It returns nil when it finds no contradiction.
type check func(ctx context.Context) error

// doubt is a contradiction together with the check that found it.
type doubt struct {
	error
	again check
}

// Unwrap returns the contradiction.
func (d *doubt) Unwrap() error {
	return d.error
}

// doubted returns a contradiction as a doubt and every other error as it is.
func doubted(err error, again check) error {
	if errors.Is(err, ErrContradiction) {
		return &doubt{err, again}
	}
	return err
}

// read returns entries of the log.
func (c *Chain) read(ctx context.Context, part Section) ([]Placed, error) {
	contents, err := c.tree.Read(ctx, part)
	var placed []Placed
	if err == nil {
		placed, err = parse(part.First, contents)
	}
	if err != nil {
		return nil, doubted(err, func(ctx context.Context) error {
			_, err := c.read(ctx, part)
			return err
		})
	}
	return placed, nil
}

// common returns the head after the last entry that both stores have, and checks that it is the same
// entry in both.
func (c *Chain) common(ctx context.Context, count uint64) (Head, error) {
	if count == 0 {
		return Head{0, entry.Empty}, nil
	}
	last, err := c.read(ctx, Section{count - 1, 1})
	if err != nil {
		return Head{}, err
	}
	leaf, err := c.index.Leaf(ctx, count-1)
	if err != nil {
		return Head{}, err
	}
	if leaf != last[0].Leaf {
		return Head{}, fmt.Errorf("entry %d differs in log and index: %w", count-1, ErrContradiction)
	}
	return Head{count, leaf}, nil
}

// finish appends the last round to the log when it did not get there.
func (c *Chain) finish(ctx context.Context, head Head, indexed uint64) (Head, error) {
	contents, err := c.index.Contents(ctx, head.Size)
	if err != nil {
		return Head{}, err
	}
	if uint64(len(contents)) != indexed-head.Size {
		return Head{}, fmt.Errorf("the log ends after %d entries, but %d were confirmed: %w",
			head.Size, indexed, ErrContradiction)
	}
	placed, err := parse(head.Size, contents)
	if err != nil {
		return Head{}, err
	}
	next, err := follow(head, placed)
	if err != nil {
		return Head{}, err
	}
	if err := c.tree.Append(ctx, head.Size, contents); err != nil {
		return Head{}, err
	}
	c.log.Info("last round finished", "count", len(contents), "entries", next.Size)
	return next, nil
}

// catchUp records the entries that the index lacks.
func (c *Chain) catchUp(ctx context.Context, head Head, size uint64) (Head, error) {
	if head.Size < size {
		c.log.Warn("index is rebuilt from the log", "indexed", head.Size, "entries", size)
	}
	for head.Size < size {
		next, err := c.restore(ctx, head, size)
		if err != nil {
			return Head{}, err
		}
		head = next
	}
	return head, nil
}

// restore records the next entries after a head.
func (c *Chain) restore(ctx context.Context, head Head, size uint64) (Head, error) {
	ctx, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()
	placed, err := c.read(ctx, Section{head.Size, min(size-head.Size, restoreSize)})
	if err != nil {
		return Head{}, err
	}
	next, err := follow(head, placed)
	if err != nil {
		return Head{}, err
	}
	return next, c.index.Restore(ctx, placed)
}

// parse reads the contents of entries that stand one after the other.
func parse(first uint64, contents [][]byte) ([]Placed, error) {
	placed := make([]Placed, 0, len(contents))
	sequence := first
	for _, content := range contents {
		stored, err := entry.Parse(content)
		if err != nil {
			return nil, fmt.Errorf("entry %d: %w: %w", sequence, ErrContradiction, err)
		}
		placed = append(placed, Placed{sequence, entry.Leaf(content), "", stored, content})
		sequence++
	}
	return placed, nil
}

// follow returns the head after entries, each of which has to name the one before it.
func follow(head Head, placed []Placed) (Head, error) {
	for _, each := range placed {
		if each.Entry.Previous != head.Leaf {
			return Head{}, fmt.Errorf("entry %d does not name the one before it: %w", each.Sequence, ErrContradiction)
		}
		head = Head{each.Sequence + 1, each.Leaf}
	}
	return head, nil
}
