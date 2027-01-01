// The gate of a new epoch (K13 LLD 6.1). Two people confirm that the installation goes on without the entries that
// are lost, when they release a halt of the whole installation (K14 LLD 3.4). Until then only those components
// may write that these two need for that, and K14 hears that the chain is halted.

package chain

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
)

const (
	// release is the type of the entry about a halt that ends.
	release = "k14.release"
	// releaser is the name in the certificate of the only unit that writes it.
	releaser = "k14"
	// observation is the change with which K14 has let a halt go.
	observation = "observation"
	// keyChange is the type of the entry about a checkpoint by a locked key from which the signing has gone on.
	keyChange = "system.checkpoint_key"
	// together is how many entries of such a type are looked at together.
	together = 100
)

// needed are the components without which nobody can release a halt: people come in through K01, K02 says who they
// are, K03 what they may do, and K14 has the halts. K18 has the keys of all of them and K22 their certificates. After
// a restore K19 has to end the action tokens before the halt is over (K18 LLD 6.2).
var needed = []string{"k01", "k02", "k03", "k13", "k14", "k18", "k19", "k22"}

// Confirmed returns nil, or that two people have not confirmed the epoch yet.
func (c *Chain) Confirmed() error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.waits {
		return c.unconfirmed()
	}
	return nil
}

// unconfirmed returns the halt of an epoch that nobody has confirmed. It names a release by somebody else than K14,
// so that whoever wonders why the epoch still waits reads that, too. It also names every checkpoint that K18 does not
// confirm, because the two people have to know that before they release the halt.
func (c *Chain) unconfirmed() *Halt {
	err := fmt.Errorf("two people have not confirmed epoch %d yet", c.number)
	if c.foreign != nil {
		err = fmt.Errorf("%w, and a release does not count: %w", err, c.foreign)
	}
	for _, tree := range c.doubtful {
		err = fmt.Errorf("%w; K18 has no record of the checkpoint of %d entries of epoch %d, whose key is locked, so "+
			"nobody knows whether it is genuine", err, tree.Size, tree.Epoch)
	}
	return &Halt{Unconfirmed, err}
}

// admits returns nil when the entries of a submission may be taken. Only the writer asks, so nothing gets past the
// gate between the question and the answer.
func (c *Chain) admits(drafts []intake.Draft) error {
	if c.waits && slices.ContainsFunc(drafts, func(draft intake.Draft) bool {
		return !slices.Contains(needed, draft.Component)
	}) {
		return c.unconfirmed()
	}
	return nil
}

// hear opens the gate when one of the entries says that two people have confirmed the epoch.
func (c *Chain) hear(placed []Placed) {
	if !c.waits {
		return
	}
	for _, each := range placed {
		c.hearChange(each)
	}
	if !slices.ContainsFunc(placed, c.confirms) {
		return
	}
	c.log.Info("two people have confirmed the epoch, entries are taken from everybody")
	if len(c.doubtful) > 0 {
		c.log.Warn("they have done that although K18 has no record of a checkpoint by a locked key", "count",
			len(c.doubtful))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waits, c.doubtful = false, nil
}

// hearChange remembers a checkpoint when an entry says that K18 does not confirm it, and forgets it when the entry says
// that K18 does.
func (c *Chain) hearChange(placed Placed) {
	if placed.Entry.Type != keyChange {
		return
	}
	var said struct {
		Epoch     uint64    `json:"epoch"`
		Size      uint64    `json:"size"`
		Root      wire.Hash `json:"root"`
		Confirmed bool      `json:"confirmed"`
	}
	if err := json.Unmarshal(placed.Entry.Fields, &said); err != nil {
		return // K13 has checked the fields before it took the entry
	}
	tree := Signed{said.Epoch, said.Size, said.Root}
	if said.Confirmed {
		c.forget(tree)
		return
	}
	c.distrust(tree)
}

// distrust remembers a checkpoint that K18 does not confirm and that an epoch has begun after.
func (c *Chain) distrust(tree Signed) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !slices.Contains(c.doubtful, tree) {
		c.doubtful = append(c.doubtful, tree)
	}
}

// forget ends the doubt about some checkpoints, or about all if none is named.
func (c *Chain) forget(trees ...Signed) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.doubtful = slices.DeleteFunc(c.doubtful, func(each Signed) bool {
		return len(trees) == 0 || slices.Contains(trees, each)
	})
}

// confirms reports whether an entry says that two people have released a halt of the installation after the epoch
// has begun. K14 sends what it could not send in time later, also releases from before.
func (c *Chain) confirms(placed Placed) bool {
	if placed.Entry.Type != release {
		return false
	}
	var said struct {
		Change string         `json:"change"`
		At     wire.Timestamp `json:"at"`
		// Second is only true when a second person has released the halt, which K14 asks for when it is one of
		// the installation.
		Second bool `json:"second_person"`
	}
	err := json.Unmarshal(placed.Entry.Fields, &said)
	if err != nil || said.Change != observation || !said.Second || !said.At.After(c.began.at.Time) {
		return false
	}
	if writer := c.nameOf(releaser); placed.Entry.Source != writer {
		c.refuse(fmt.Errorf("entry %d is by %q, and only %q may write it",
			placed.Sequence, placed.Entry.Source, writer))
		return false
	}
	return true
}

// refuse remembers a release that somebody else than K14 has written.
func (c *Chain) refuse(foreign error) {
	c.log.Error("a release by somebody else than K14 does not confirm the epoch", "error", foreign)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.foreign = foreign
}

// seek opens the gate after a start when the epoch has the entry that confirms it. It looks for doubtful checkpoints
// first, so that nobody reads that the epoch waits without reading of them.
func (c *Chain) seek(ctx context.Context, head Head) error {
	ctx, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()
	for _, kind := range []string{keyChange, release} {
		if err := c.hearAll(ctx, confirmed{c.epoch, head.Size}, kind); err != nil {
			return err
		}
	}
	return nil
}

// hearAll hears the entries of a type, as long as the epoch waits.
func (c *Chain) hearAll(ctx context.Context, of confirmed, kind string) error {
	query := Query{Type: kind, Limit: together}
	for more := c.waits; more && c.waits; {
		var found []Placed
		var err error
		if found, more, err = of.search(ctx, query); err != nil {
			return err
		}
		c.hear(found)
		if more {
			query.First = found[len(found)-1].Sequence + 1
		}
	}
	return nil
}
