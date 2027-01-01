// Entries: what they say, their place in the tree, and the order they stand in (K13 LLD 5.3, 3, 5 and 7).

package verification

import (
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/auditpackage"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/contracts"
)

// entry checks a line with an entry.
func (c *check) entry(line auditpackage.Line) error {
	entry, err := auditpackage.ParseEntry(line.Entry)
	if err != nil {
		return err
	}
	at, err := c.enter(entry.Epoch)
	if err != nil {
		return err
	}
	place := fmt.Sprintf("epoch %d, entry %d", entry.Epoch, entry.Sequence)
	if entry.Sequence < at.next {
		return fmt.Errorf("%s: it comes after entry %d", place, at.next-1)
	}
	c.content(at, place, entry, line.Withheld)
	if at.last == nil {
		c.report.Faults.add("%s: the package has no checkpoint to prove it with", place)
	} else if err := at.last.Includes(entry.Sequence, entry.Leaf, line.Inclusion); err != nil {
		c.report.Faults.add("%s: it is not in the tree of checkpoint %d: %v", place, at.last.Size, err)
	}
	c.order(at, place, entry)
	c.begins(at, place, entry)
	c.gap(at, entry)
	at.Entries++
	at.LastEntry, at.next, at.leaf = entry.Sequence, entry.Sequence+1, entry.Leaf
	return nil
}

// content checks that an entry says what it said when it was written, and nothing that its type does not
// allow.
func (c *check) content(at *epoch, place string, entry auditpackage.Entry, withheld bool) {
	switch {
	case entry.Content == entry.Leaf:
	case withheld && c.contracts.MayHavePersonalParts(entry):
		at.withheld++
	default:
		c.report.Faults.add("%s: it was changed. What it says does not lead to its leaf", place)
	}
	err := c.contracts.CheckEntry(entry, c.report.Package.Installation)
	switch {
	case errors.Is(err, contracts.ErrUnknown):
		at.unknown++
		at.example = fmt.Sprintf("%.80s version %d", entry.Type, entry.Version)
	case err != nil:
		c.report.Faults.add("%s: %v", place, err)
	}
}

// order checks that no entry is missing where none may be, and that each names the one before it.
func (c *check) order(at *epoch, place string, entry auditpackage.Entry) {
	first, selection := at.Entries == 0, c.report.Package.Selection
	if first {
		at.FirstEntry = entry.Sequence
	}
	if entry.Sequence > at.next && (selection.Everything() || (!first && selection.Gapless())) {
		c.missing(at, entry.Sequence)
	}
	if first || entry.Sequence > at.next {
		at.Ranges++
	}
	var before wire.Hash
	switch {
	case entry.Sequence == 0:
		before = auditpackage.Nothing
	case !first && entry.Sequence == at.next:
		before = at.leaf
	default:
		return // the one before is not in the package
	}
	if entry.Previous != before {
		c.report.Faults.add("%s: it does not name the entry that stands before it", place)
	}
}

// missing says that the entries before a number are not there.
func (c *check) missing(at *epoch, end uint64) {
	c.report.Faults.add("epoch %d: %d entries are missing, from number %d on", at.Number, end-at.next, at.next)
}

// gap takes down when there were no time stamps, as the evidence chain itself says it. A gap has an entry
// when it begins and one when it ends (K13 LLD 4.2).
func (c *check) gap(at *epoch, entry auditpackage.Entry) {
	if entry.Type != "system.timestamp.gap" {
		return
	}
	if !c.contracts.Knows(entry) {
		at.gap = wire.Timestamp{} // it can be the end of the gap before it
		c.report.Unchecked.add("epoch %d, entry %d: when there were no time stamps. This program does not know "+
			"version %d of %s", entry.Epoch, entry.Sequence, entry.Version, entry.Type)
		return
	}
	var said struct {
		From   wire.Timestamp `json:"from"`
		To     wire.Timestamp `json:"to"`
		Reason string         `json:"reason"`
	}
	if err := json.Unmarshal(entry.Fields, &said); err != nil {
		c.report.Faults.add("epoch %d, entry %d: %v", entry.Epoch, entry.Sequence, err)
		return
	}
	if said.To.IsZero() {
		at.gap = said.From
		return
	}
	at.gap = wire.Timestamp{}
	at.Gaps.add("from %s to %s (%s)", said.From, said.To, said.Reason)
}
