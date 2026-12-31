// Checkpoints: their signatures, what each has in common with the one before, and their time stamps (K13
// LLD 5.3, 1, 2 and 4).

package verification

import (
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/auditpackage"
)

// checkpoint checks a line with a checkpoint.
func (c *check) checkpoint(line auditpackage.Line) error {
	given := line.Checkpoint
	at, err := c.enter(given.Epoch)
	if err != nil {
		return err
	}
	place := fmt.Sprintf("epoch %d, checkpoint %d", given.Epoch, given.Size)
	if at.Entries > 0 || (at.Lost > 0 && !line.Lost) {
		return fmt.Errorf("%s: it does not stand where checkpoints have their place", place)
	}
	said, err := checkpoint.Open([]byte(given.Note), at.origin, c.keys...)
	if err != nil {
		c.report.Faults.add("%s: %v", place, err)
		// Only to go on: whatever hangs on this one has no value any more, but may show more faults.
		said = checkpoint.Checkpoint{Origin: at.origin, Size: given.Size, Root: given.Root}
	}
	if said.Size != given.Size || said.Root != given.Root {
		c.report.Faults.add("%s: its note is about a tree with %d entries and the root %s", place, said.Size, said.Root)
	}
	c.compare(place, said)
	c.stamp(at, place, said, line)
	c.follow(at, place, said, line)
	return nil
}

// follow checks that the tree of a checkpoint contains the one of the checkpoint before it.
func (c *check) follow(at *epoch, place string, said checkpoint.Checkpoint, line auditpackage.Line) {
	if at.last != nil && said.Size <= at.last.Size {
		c.report.Faults.add("%s: its tree is not larger than the one before, with %d entries", place, at.last.Size)
	}
	if line.Lost {
		at.Lost++
		if said.Size > at.gone.Size {
			at.gone = said
		}
		return
	}
	if at.last != nil && said.Size > at.last.Size {
		if err := said.Contains(*at.last, line.Consistency); err != nil {
			c.report.Faults.add("%s: something before it was changed or removed. It does not contain checkpoint %d: %v",
				place, at.last.Size, err)
		}
	}
	at.Checkpoints++
	at.last, at.Size = &said, said.Size
}

// stamp checks the time stamp of a checkpoint, if it has one.
func (c *check) stamp(at *epoch, place string, said checkpoint.Checkpoint, line auditpackage.Line) {
	token := line.Checkpoint.TimestampToken
	if len(token) == 0 {
		return
	}
	at.Stamps.Count++
	at.stamped = append(at.stamped, stamped{size: said.Size, root: said.Root})
	if c.trust.Authorities == nil {
		return
	}
	stamp, err := timestamp.Open(token, []byte(line.Checkpoint.Note), c.trust.Authorities)
	if err != nil {
		c.report.Faults.add("%s: %v", place, err)
		return
	}
	at.stamped[len(at.stamped)-1].at = stamp.Time
	if at.Stamps.First.IsZero() {
		at.Stamps.First = stamp.Time
	}
	at.Stamps.Last = stamp.Time
	if !line.Lost {
		at.Stamps.Size = said.Size
	}
	if name := stamp.Signer.Subject.String(); !slices.Contains(at.Stamps.Authorities, name) {
		at.Stamps.Authorities = append(at.Stamps.Authorities, name)
	}
}
