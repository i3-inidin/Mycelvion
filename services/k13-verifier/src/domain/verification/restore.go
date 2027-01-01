// How an epoch begins after a restore that has lost entries (K13 LLD 5.3, 6, and 6.1).

package verification

import (
	"encoding/json/v2"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/auditpackage"
)

const (
	// restoreType is the type of the first entry of every epoch after the first one.
	restoreType = "system.restore"
	// late is how long before that entry a time stamp can have come without being named there. K13 asks which one
	// was the last and then writes the entry, while its service for time stamps goes on (K13 LLD 6.1).
	late = time.Hour
)

// Restore is what the entry says with which an epoch begins.
type Restore struct {
	Epoch uint64 `json:"epoch"`
	// LostFrom and LostTo are numbers of the epoch before.
	LostFrom uint64 `json:"lost_from"`
	LostTo   uint64 `json:"lost_to"`
	// Witnessed is the size of the last checkpoint that somebody outside has confirmed.
	Witnessed     uint64    `json:"last_witnessed_checkpoint"`
	WitnessedRoot wire.Hash `json:"last_witnessed_root"`
	RestoredSize  uint64    `json:"restored_size"`
	RestoredRoot  wire.Hash `json:"restored_root"`
	Reason        string    `json:"reason"`
}

// begins checks that a restore stands where an epoch begins and nowhere else, and that it says about the
// epoch before what the checkpoints of that epoch prove.
func (c *check) begins(at *epoch, place string, entry auditpackage.Entry) {
	begins, restore := at.Number > 1 && entry.Sequence == 0, entry.Type == restoreType
	if restore && !c.contracts.Knows(entry) {
		at.unread = begins
		c.report.Unchecked.add("%s: what this %s says, and whether it may stand there. This program does not know "+
			"version %d of it", place, restoreType, entry.Version)
		return
	}
	if begins != restore {
		c.report.Faults.add("%s: an epoch after the first one begins with a %s, and it stands nowhere else. "+
			"This is a %.80s", place, restoreType, entry.Type)
	}
	if !begins || !restore {
		return
	}
	var said Restore
	if err := json.Unmarshal(entry.Fields, &said); err != nil {
		c.report.Faults.add("%s: %v", place, err)
		return
	}
	at.Restore = &said
	if said.Epoch != at.Number {
		c.report.Faults.add("%s: it says that it begins epoch %d", place, said.Epoch)
	}
	if c.before != nil {
		c.compareRestore(place, said)
		c.compareStamps(place, said, entry.Time)
	}
}

// compareRestore compares what a restore says with the checkpoints of the epoch before. K13 may name more entries
// as lost than any checkpoint is about, because its index can know them longer than its log.
func (c *check) compareRestore(place string, said Restore) {
	before := c.before
	restored := auditpackage.Nothing
	if before.last != nil {
		restored = before.last.Root
	}
	if said.RestoredSize != before.Size || said.RestoredRoot != restored {
		c.report.Faults.add("%s: it says that %d entries were restored. The last checkpoint of epoch %d that is not "+
			"lost is about another tree, with %d entries", place, said.RestoredSize, before.Number, before.Size)
	}
	proven := max(said.Witnessed, before.gone.Size)
	switch {
	case max(proven, said.LostTo+1) <= said.RestoredSize:
		c.report.Faults.add("%s: nothing was lost, so there was no reason for a new epoch", place)
	case said.LostFrom != said.RestoredSize || said.LostTo+1 < proven:
		c.report.Faults.add("%s: it names the entries %d to %d as lost. At least those from %d to %d are", place,
			said.LostFrom, said.LostTo, said.RestoredSize, max(proven, said.LostTo+1)-1)
	case said.LostTo+1 > proven:
		c.report.Limits.add("epoch %d: whether the entries %d to %d were there before the restore. No checkpoint is "+
			"about them", before.Number, max(proven, said.LostFrom), said.LostTo)
	}
}

// compareStamps compares what a restore says about the last checkpoint with a time stamp with those of the epoch
// before. An older one is right if the later ones came so late that K13 may not have heard of them.
func (c *check) compareStamps(place string, said Restore, written wire.Timestamp) {
	before, named, passed := c.before, said.Witnessed == 0, stamped{}
	for _, each := range before.stamped {
		switch {
		case each.size == said.Witnessed:
			named = each.root == said.WitnessedRoot
		case each.size > max(said.Witnessed, passed.size) && !each.at.After(written.Add(-late)):
			passed = each
		}
	}
	switch {
	case len(before.stamped) == 0:
		c.report.Unchecked.add("epoch %d: what was lost before it. No checkpoint of epoch %d has a time stamp, so "+
			"only the installation says it", c.now.Number, before.Number)
	case !named:
		c.report.Faults.add("%s: it names %d as the size of the last checkpoint with a time stamp. In epoch %d no "+
			"checkpoint about that tree has one", place, said.Witnessed, before.Number)
	case passed.size > 0 && passed.at.IsZero():
		c.report.Unchecked.add("epoch %d: whether checkpoint %d of epoch %d had its time stamp before the restore. "+
			"The restore does not name it", c.now.Number, passed.size, before.Number)
	case passed.size > 0:
		c.report.Faults.add("%s: it names %d as the size of the last checkpoint with a time stamp. Checkpoint %d has "+
			"had one since %s", place, said.Witnessed, passed.size, wire.At(passed.at))
	}
}
