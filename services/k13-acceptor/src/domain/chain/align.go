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
// the log, also those of the epochs that have ended. Everything else is a contradiction: entries that were
// confirmed are missing, or were replaced.
func (c *Chain) align(ctx context.Context) (Head, error) {
	step, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()
	size, err := c.tree.Size(step)
	if err != nil {
		return Head{}, err
	}
	if err := c.trace(step); err != nil {
		return Head{}, err
	}
	if err := c.vet(step, size); err != nil {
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
		head, err = c.finish(step, head, indexed)
	} else {
		head, err = c.catchUp(ctx, confirmed{c.epoch, size}, head)
	}
	for _, each := range c.past {
		if err == nil {
			err = c.reindex(ctx, each)
		}
	}
	if err == nil {
		err = c.settle(ctx)
	}
	if err == nil {
		err = c.seek(ctx, head)
	}
	return head, err
}

// vet returns nil when nothing speaks against a log of a size: what was found wrong is right again, and
// it is the log that was signed last. What the index lacks is not the fault of the log.
func (c *Chain) vet(ctx context.Context, size uint64) error {
	if err := c.recall(ctx); err != nil {
		return err
	}
	if err := c.settle(ctx); err != nil && !errors.Is(err, ErrIncomplete) {
		return err
	}
	return c.identify(ctx, size)
}

// identify compares the log with the tree that was signed last. A log that does not contain that tree was
// changed or comes from an older backup, and an entry in the place of a lost one would contradict what
// others hold in their hands. Once is enough: as long as the process runs, the tree has to prove that it
// contains the one seen before.
//
// A tree of this epoch whose signatures K18 does not confirm is compared as well, because a log that does not contain
// it is wrong. But nothing goes on from it. Of an epoch that has ended it is enough: two people confirm the new one.
// They read of it also when this unit starts again before the signer has written that it has gone on from it.
func (c *Chain) identify(ctx context.Context, size uint64) error {
	if c.identified {
		return nil
	}
	last, err := c.checkpoints.Latest(ctx, Which{})
	if errors.Is(err, ErrUnsigned) {
		c.log.Info("there is no checkpoint to compare the log with", "entries", size)
		c.identified = true
		return nil
	}
	if err != nil && !isDoubtful(last, err) {
		return fmt.Errorf("the log cannot be compared with the last checkpoint: %w", err)
	}
	if wrong := c.follows(ctx, size, last); wrong != nil {
		return wrong
	}
	if err != nil {
		if last.Epoch == c.number {
			return fmt.Errorf("the log contains the last checkpoint, but that one may be forged: %w", err)
		}
		c.distrust(last)
	}
	c.identified = true
	return nil
}

// isDoubtful reports whether an answer has a tree that is only good for an accusation.
func isDoubtful(tree Signed, err error) bool {
	return tree.Size > 0 && errors.Is(err, ErrUnrecorded)
}

// follows returns nil when the log goes on from the tree that was signed last. That is a tree of the epoch
// before as long as nobody has signed the change to this one. What is left has to contain it then, or it has
// more entries and the beginning of this epoch says that they are lost.
func (c *Chain) follows(ctx context.Context, size uint64, last Signed) error {
	of := confirmed{c.epoch, size}
	if len(c.past) > 0 && last.Epoch == c.past[0].number {
		of = c.past[0]
		if last.Size > of.size && last.Size <= c.began.LostTo+1 {
			c.log.Info("the last checkpoint is about entries that are lost", "entries", last.Size)
			return nil
		}
	}
	if last.Epoch != of.number || last.Size > of.size {
		return fmt.Errorf("the log has %d entries of epoch %d, the last checkpoint is about %d of epoch %d: %w",
			of.size, of.number, last.Size, last.Epoch, ErrContradiction)
	}
	if err := of.contains(ctx, last); err != nil {
		return err
	}
	c.log.Info("the log contains the tree of the last checkpoint", "entries", last.Size)
	return nil
}

// contains returns nil when the log has the tree that was signed.
func (e confirmed) contains(ctx context.Context, tree Signed) error {
	root, err := e.record.Root(ctx, tree.Size)
	if err != nil {
		return err
	}
	if root != tree.Root {
		return fmt.Errorf("the first %d entries of epoch %d are not those of the last checkpoint: %w",
			tree.Size, e.number, ErrContradiction)
	}
	return nil
}

// read returns entries of the log.
func (e epoch) read(ctx context.Context, part Section) ([]Placed, error) {
	contents, err := e.record.Read(ctx, part)
	var placed []Placed
	if err == nil {
		placed, err = parse(part.First, contents)
	}
	if err != nil {
		return nil, doubted(err, Spot{e.number, ofEntries, part.First, part.Count})
	}
	return placed, nil
}

// common returns the head after the last entry that both stores have, and checks that it is the same
// entry in both.
func (e epoch) common(ctx context.Context, count uint64) (Head, error) {
	if count == 0 {
		return Head{0, entry.Empty}, nil
	}
	last, err := e.read(ctx, Section{count - 1, 1})
	if err != nil {
		return Head{}, err
	}
	return Head{count, last[0].Leaf}, e.agree(ctx, last)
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

// catchUp records the entries behind a head, which the index of an epoch lacks.
func (c *Chain) catchUp(ctx context.Context, of confirmed, head Head) (Head, error) {
	if head.Size < of.size {
		c.log.Warn("index is rebuilt from the log", "indexed", head.Size, "entries", of.size)
	}
	for head.Size < of.size {
		next, err := of.restore(ctx, head)
		if err != nil {
			return Head{}, err
		}
		head = next
	}
	return head, nil
}

// restore records the next entries after a head.
func (e confirmed) restore(ctx context.Context, head Head) (Head, error) {
	ctx, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()
	placed, err := e.read(ctx, Section{head.Size, min(e.size-head.Size, restoreSize)})
	if err != nil {
		return Head{}, err
	}
	next, err := follow(head, placed)
	if err != nil {
		return Head{}, err
	}
	return next, e.index.Restore(ctx, placed)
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
