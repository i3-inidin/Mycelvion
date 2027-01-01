// The epochs of the chain (K13 LLD 6.1). After a loss it goes on in a new one, with a log and an index of its
// own. What is left of the epochs before stays readable, and is guarded like the one that takes entries.

package chain

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Beginning is the type of the first entry of every epoch but the first one. It says what is left of the epoch
// before it.
const Beginning = "system.restore"

const (
	// first is the epoch of a new installation.
	first = 1
	// acceptor is the name in the certificate of the only unit that writes a Beginning.
	acceptor = "k13"
)

// beginning is what that entry says.
type beginning struct {
	Epoch uint64 `json:"epoch"`
	// LostFrom and LostTo are the numbers of the first and of the last entry that is lost.
	LostFrom uint64 `json:"lost_from"`
	LostTo   uint64 `json:"lost_to"`
	// Witnessed and WitnessedRoot are those of the last checkpoint with a time stamp. They are empty when none had
	// one.
	Witnessed     uint64    `json:"last_witnessed_checkpoint,omitzero"`
	WitnessedRoot wire.Hash `json:"last_witnessed_root,omitzero"`
	// Size and Root are those of the tree that is left.
	Size   uint64    `json:"restored_size"`
	Root   wire.Hash `json:"restored_root"`
	Reason string    `json:"reason"`

	// at is when the entry was written.
	at wire.Timestamp
}

// epoch has the log and the index of one epoch.
type epoch struct {
	number uint64
	index  Index
	record Record
}

// active is the epoch that takes entries, with its log for writing.
type active struct {
	epoch
	tree Tree
}

// confirmed is an epoch with the number of its entries that count. When it has ended, these are the entries that
// are left; the index still has rows of those that were lost.
type confirmed struct {
	epoch
	size uint64
}

// Epoch returns the number of the epoch that takes entries.
func (c *Chain) Epoch() uint64 {
	number, _ := c.Position()
	return number
}

// epochs returns all epochs, the last one first: it is the one that takes entries. Before the writer has
// compared index and log for the first time nobody knows what is confirmed.
func (c *Chain) epochs() ([]confirmed, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.head.Leaf == "" {
		return nil, c.halt
	}
	return append([]confirmed{{c.epoch, c.head.Size}}, c.past...), nil
}

// find returns the epoch with a number.
func (c *Chain) find(number uint64) (confirmed, error) {
	all, err := c.epochs()
	if err != nil {
		return confirmed{}, err
	}
	for _, each := range all {
		if each.number == number {
			return each, nil
		}
	}
	return confirmed{}, fmt.Errorf("epoch %d: %w", number, ErrNotFound)
}

// Oldest returns when the first entry of the installation was accepted, or ErrNotFound when a loss has left nothing of
// the first epoch. The first entry of a later one says nothing about the time before it.
func (c *Chain) Oldest(ctx context.Context) (wire.Timestamp, error) {
	found, err := c.Entry(ctx, first, 0)
	return found.Entry.Time, err
}

// trace finds the epochs that have ended. Each epoch says in its first entry what is left of the one before it.
func (c *Chain) trace(ctx context.Context) error {
	if c.traced {
		return nil
	}
	var past []confirmed
	var began beginning
	for next := c.epoch; next.number > first; next = past[len(past)-1].epoch {
		said, err := next.begins(ctx, c.nameOf(acceptor))
		if err != nil {
			return err
		}
		if len(past) == 0 {
			began = said
		}
		before, err := c.reopen(ctx, next.number-1, said)
		if err != nil {
			return err
		}
		past = append(past, before)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.past, c.began, c.traced = past, began, true
	return nil
}

// reopen returns an epoch that has ended, when its log has the tree that the next epoch says is left.
func (c *Chain) reopen(ctx context.Context, number uint64, left beginning) (confirmed, error) {
	index, record, err := c.archive.Ended(number, left.Size, left.Root)
	if err != nil {
		return confirmed{}, err
	}
	_, err = record.Root(ctx, left.Size)
	return confirmed{epoch{number, index, record}, left.Size}, doubted(err, Spot{number, ofRoot, left.Size, 0})
}

// begins returns what the first entry of an epoch says about the one before it. Only the acceptor, by its whole name,
// can have written it.
func (e epoch) begins(ctx context.Context, writer string) (beginning, error) {
	read, err := e.read(ctx, Section{0, 1})
	if err != nil {
		return beginning{}, err
	}
	stored := read[0].Entry
	said := beginning{at: stored.Time}
	if stored.Type != Beginning {
		err = errors.New("it is a " + stored.Type)
	} else if stored.Source != writer {
		err = fmt.Errorf("it is by %q, and only %q may write it", stored.Source, writer)
	} else if err = json.Unmarshal(stored.Fields, &said); err == nil && said.Epoch != e.number {
		err = fmt.Errorf("it is that of epoch %d", said.Epoch)
	}
	if err != nil {
		return beginning{}, fmt.Errorf("the first entry of epoch %d: %w: %w", e.number, ErrContradiction, err)
	}
	return said, nil
}

// reindex records those entries of an epoch that has ended which its index lacks.
func (c *Chain) reindex(ctx context.Context, of confirmed) error {
	step, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()
	indexed, err := of.index.Size(step)
	if err != nil {
		return err
	}
	head, err := of.common(step, min(of.size, indexed))
	if err != nil {
		return err
	}
	_, err = c.catchUp(ctx, of, head)
	return err
}
