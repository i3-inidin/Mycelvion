// How an epoch begins after a restore that has lost entries (K13 LLD 5.3, 6, and 6.1).

package verification

import (
	"encoding/json/v2"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/auditpackage"
)

// restoreType is the type of the first entry of every epoch after the first one.
const restoreType = "system.restore"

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
	SecondPerson  bool      `json:"second_person"`
}

// begins checks that a restore stands where an epoch begins and nowhere else, and that it says about the
// epoch before what the checkpoints of that epoch prove.
func (c *check) begins(at *epoch, place string, entry auditpackage.Entry) {
	begins, restore := at.Number > 1 && entry.Sequence == 0, entry.Type == restoreType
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
	if !said.SecondPerson {
		c.report.Faults.add("%s: no second person has confirmed the new epoch", place)
	}
	if c.before != nil {
		c.compareRestore(place, said)
	}
}

// compareRestore compares what a restore says with the checkpoints of the epoch before.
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
	lost := max(said.Witnessed, before.gone.Size)
	switch {
	case before.stamped.Size == 0:
		c.report.Unchecked.add("epoch %d: what was lost before it. No checkpoint of epoch %d has a time stamp, so "+
			"only the installation says it", c.now.Number, before.Number)
	case said.Witnessed != before.stamped.Size || said.WitnessedRoot != before.stamped.Root:
		c.report.Faults.add("%s: it names %d as the size of the last checkpoint with a time stamp. In epoch %d that "+
			"is another tree, with %d entries", place, said.Witnessed, before.Number, before.stamped.Size)
	}
	if lost <= said.RestoredSize {
		c.report.Faults.add("%s: nothing was lost, so there was no reason for a new epoch", place)
		return
	}
	if said.LostFrom != said.RestoredSize || said.LostTo+1 < lost {
		c.report.Faults.add("%s: it names the entries %d to %d as lost. At least those from %d to %d are", place,
			said.LostFrom, said.LostTo, said.RestoredSize, lost-1)
	}
}
