// How the chain goes on in a new epoch after a loss (K13 LLD 6.1). What is lost the chain finds out itself, and that
// it may go on without it the administrator permits. Neither of the two begins an epoch alone.

package chain

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/personal"
)

// errComplete is returned when no entry is lost, so that no epoch has to begin.
var errComplete = errors.New("no entries are lost, something else is wrong")

// Permission lets the chain begin an epoch when entries are lost. The zero value permits nothing.
type Permission struct {
	// Epoch is the number of the epoch that may begin.
	Epoch uint64
	// Reason is how the entries got lost, in the words of the entry about it.
	Reason string
	// Until is when the permission ends.
	Until time.Time
}

// covers returns nil when an epoch may begin now.
func (p Permission) covers(epoch uint64) error {
	switch {
	case p.Epoch != epoch:
		return fmt.Errorf("the next one is epoch %d", epoch)
	case !time.Now().Before(p.Until):
		return errors.New("the permission has ended")
	}
	return nil
}

// enter returns the head from which the chain goes on. That is in the next epoch, if entries of this one are lost
// and the administrator permits it.
func (c *Chain) enter(ctx context.Context) (Head, error) {
	head, err := c.align(ctx)
	if c.may.Epoch == 0 || !errors.Is(err, ErrContradiction) {
		return head, err
	}
	if refused := c.begin(ctx); refused != nil {
		return Head{}, fmt.Errorf("%w; epoch %d does not begin: %w", err, c.may.Epoch, refused)
	}
	return c.align(ctx)
}

// begin goes over to the next epoch.
func (c *Chain) begin(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()
	if err := c.may.covers(c.number + 1); err != nil {
		return err
	}
	begun, err := c.begun(ctx)
	if err == nil && !begun {
		err = c.found(ctx)
	}
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.active, c.next = c.next, active{}
	c.head, c.past, c.waits, c.foreign = Head{}, nil, true, nil
	c.traced, c.identified = false, false
	return nil
}

// begun reports whether the next epoch has its first entry. An attempt that took too long may have come through.
func (c *Chain) begun(ctx context.Context) (bool, error) {
	if c.next.tree == nil {
		return false, nil
	}
	size, err := c.next.tree.Size(ctx)
	return size > 0, err
}

// found writes the first entry of the next epoch. The index gets it like every entry that it lacks.
func (c *Chain) found(ctx context.Context) error {
	said, err := c.lost(ctx)
	if err != nil {
		return err
	}
	draft, err := c.draft(Beginning, said)
	if err != nil {
		return err
	}
	placed, err := put(Head{0, entry.Empty}, draft, personal.Parts{})
	if err != nil {
		return err
	}
	if c.next.tree == nil {
		index, tree, err := c.archive.Begin(said.Epoch)
		if err != nil {
			return err
		}
		c.next = active{epoch{said.Epoch, index, tree}, tree}
	}
	indexed, err := c.next.index.Size(ctx)
	if err != nil {
		return err
	}
	if indexed > 0 {
		return fmt.Errorf("it has begun before, and its %d entries are lost as well", indexed)
	}
	c.log.Warn("a new epoch begins, because entries are lost", "entries", said.Size,
		"count", said.LostTo+1-said.LostFrom, "reason", said.Reason)
	return c.next.tree.Append(ctx, 0, [][]byte{placed.Content})
}

// lost returns what is left of this epoch and what is not. It returns an error when nothing is lost, or when what
// is left is not what was written. It asks about the checkpoints anew: K18 can confirm now what it did not confirm when
// an epoch could not begin before.
func (c *Chain) lost(ctx context.Context) (beginning, error) {
	c.forget()
	if err := c.trace(ctx); err != nil {
		return beginning{}, err
	}
	size, err := c.tree.Size(ctx)
	if err != nil {
		return beginning{}, err
	}
	left := confirmed{c.epoch, size}
	whole, err := c.whole(ctx, size)
	if err != nil {
		return beginning{}, err
	}
	if err := c.genuine(ctx, left); err != nil {
		return beginning{}, err
	}
	root, err := left.record.Root(ctx, size)
	if err != nil {
		return beginning{}, err
	}
	stamped, err := c.signed(ctx, Which{Epoch: c.number, Stamped: true})
	if err != nil {
		return beginning{}, err
	}
	return beginning{
		Epoch: c.number + 1, LostFrom: size, LostTo: whole - 1, Witnessed: stamped.Size, WitnessedRoot: stamped.Root,
		Size: size, Root: root, Reason: c.may.Reason,
	}, nil
}

// whole returns how many entries this epoch had, as far as somebody still knows it: the last checkpoint, or the
// index. The error is errComplete when the log has all of them, or can get them.
func (c *Chain) whole(ctx context.Context, size uint64) (uint64, error) {
	last, err := c.signed(ctx, Which{})
	if err != nil {
		return 0, err
	}
	if last.Epoch > c.number {
		return 0, fmt.Errorf("epoch %d has begun before, and its log is lost as well", last.Epoch)
	}
	if last.Epoch < c.number { // nobody has signed anything of this epoch yet
		last.Size = 0
	}
	indexed, err := c.index.Size(ctx)
	if err != nil {
		return 0, err
	}
	kept, err := c.index.Contents(ctx, size)
	if err != nil {
		return 0, err
	}
	if last.Size <= size && indexed <= size+uint64(len(kept)) {
		return 0, errComplete
	}
	return max(last.Size, indexed), nil
}

// genuine returns nil when what is left of this epoch is what was written: the index says the same about its end,
// it contains the last checkpoint about as many entries, and nothing that was found wrong is in it.
func (c *Chain) genuine(ctx context.Context, left confirmed) error {
	indexed, err := c.index.Size(ctx)
	if err != nil {
		return err
	}
	if _, err := left.common(ctx, min(left.size, indexed)); err != nil {
		return err
	}
	if err := c.witnessed(ctx, left); err != nil {
		return err
	}
	if c.suspect == nil {
		return nil
	}
	if c.suspect.Epoch != c.number {
		return c.revisit(ctx, *c.suspect)
	}
	if part, there := c.suspect.within(left.size); there {
		return left.look(ctx, part)
	}
	return nil
}

// witnessed returns nil when what is left contains the last checkpoint about as many entries, if there is one.
func (c *Chain) witnessed(ctx context.Context, left confirmed) error {
	if left.size == 0 {
		return nil
	}
	within, err := c.signed(ctx, Which{Epoch: left.number, Within: left.size})
	if err != nil || within.Size == 0 {
		return err
	}
	return left.contains(ctx, within)
}

// signed returns the last checkpoint among some, or one without entries when there is none. One whose signatures K18
// does not confirm counts here, because two people look at the epoch before it is confirmed. They read of it (gate.go).
func (c *Chain) signed(ctx context.Context, among Which) (Signed, error) {
	last, err := c.checkpoints.Latest(ctx, among)
	if errors.Is(err, ErrUnsigned) {
		return Signed{}, nil
	}
	if isDoubtful(last, err) {
		c.log.Warn("K18 has no record of a checkpoint by a locked key, and it counts as signed", "entries", last.Size)
		c.distrust(last)
		return last, nil
	}
	return last, err
}
