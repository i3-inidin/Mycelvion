// How index and log come together after a start or a failure (K13 LLD 3.1 and 6.1).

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
// A round goes to the index first. So the index may be ahead of the log by the last round, and that
// round is finished with the content the index still has. An index that is behind was restored or
// created anew, and gets the entries from the log. Everything else is a contradiction: entries that
// were confirmed are missing, or were replaced.
func (c *Chain) align(ctx context.Context) (Head, error) {
	step, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()
	size, err := c.tree.Size(step)
	if err != nil {
		return Head{}, err
	}
	if c.suspect.Count > 0 {
		if _, err := c.read(step, size, c.suspect); err != nil {
			return Head{}, err
		}
		c.suspect = Section{}
	}
	indexed, err := c.index.Size(step)
	if err != nil {
		return Head{}, err
	}
	head, err := c.common(step, size, min(size, indexed))
	if err != nil {
		return Head{}, err
	}
	if indexed > size {
		return c.finish(step, head, indexed)
	}
	return c.catchUp(ctx, head, size)
}

// read returns entries of the log. A section that contradicts itself is remembered: the comparison
// after a failure looks at the last entries only, and must not let the chain go on before this section
// is right again.
func (c *Chain) read(ctx context.Context, size uint64, part Section) ([]Placed, error) {
	contents, err := c.tree.Read(ctx, size, part)
	if err != nil {
		if errors.Is(err, ErrContradiction) {
			c.suspect = part
		}
		return nil, err
	}
	placed, err := parse(part.First, contents)
	if err != nil {
		c.suspect = part
	}
	return placed, err
}

// common returns the head after the last entry that both stores have, and checks that it is the same
// entry in both.
func (c *Chain) common(ctx context.Context, size, count uint64) (Head, error) {
	if count == 0 {
		return Head{0, entry.Empty}, nil
	}
	last, err := c.read(ctx, size, Section{count - 1, 1})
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
	c.log.Info("last round finished", "entries", len(contents), "size", next.Size)
	return next, nil
}

// catchUp records the entries that the index lacks.
func (c *Chain) catchUp(ctx context.Context, head Head, size uint64) (Head, error) {
	if head.Size < size {
		c.log.Warn("index is rebuilt from the log", "indexed", head.Size, "size", size)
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
	placed, err := c.read(ctx, size, Section{head.Size, min(size-head.Size, restoreSize)})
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
