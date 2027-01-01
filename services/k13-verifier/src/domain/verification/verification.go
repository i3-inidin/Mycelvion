// Package verification checks an audit package without access to the installation that made it (K13 LLD
// 5.3). It believes nothing that the package only says: an entry counts by its proof, a proof by the
// checkpoint it leads to, a checkpoint by its signatures and by the one before it.
package verification

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/auditpackage"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/contracts"
)

// Lines are the lines of a package in their order. After the last one Next returns io.EOF.
type Lines interface {
	Next() (auditpackage.Line, error)
}

// Trust is what the reader knows from somewhere else than the package.
type Trust struct {
	// Keys are the keys of the installation, or nil.
	Keys []jose.PublicKey
	// Authorities are the certificates that count for time stamps, or nil.
	Authorities *timestamp.Authorities
	// Checkpoints are notes that the installation gave away earlier, by the names of their files.
	Checkpoints map[string][]byte
}

// check is what has to be remembered while a package is read: only the last line of each kind, and which
// checkpoints have a time stamp, so that a package may have any length.
type check struct {
	trust     Trust
	contracts *contracts.Contracts
	report    *Report
	keys      []jose.PublicKey
	known     []*known
	// now is the epoch that is being read. before is the one before it, if the package has it.
	now, before *epoch
	counted     auditpackage.End
	ended       bool
}

// epoch is what has to be remembered of an epoch.
type epoch struct {
	*Epoch
	origin string
	// last is the last checkpoint that is not lost, or nil. Entries are proven with it.
	last *checkpoint.Checkpoint
	// gone is the largest checkpoint that is lost, and stamped are all with a time stamp, lost ones included.
	gone    checkpoint.Checkpoint
	stamped []stamped
	// next is the number after that of the last entry, and leaf the leaf of the last entry.
	next uint64
	leaf wire.Hash
	// gap is when time stamps began to be missing, as long as no entry names the end.
	gap wire.Timestamp
	// unread says that the epoch begins with a restore in a version that this program does not know.
	unread bool
	// withheld and unknown count entries whose content or type could not be checked, and example is one of
	// those types.
	withheld, unknown int
	example           string
}

// stamped is a checkpoint with a time stamp.
type stamped struct {
	size uint64
	root wire.Hash
	// at is when it had one, by the word of the authority. It is zero when the time stamp could not be checked.
	at time.Time
}

// Verify checks a package. It goes on after a fault, so that the report names all of them. Only when the
// lines have a form or an order that cannot be understood, it stops, and the report says where.
func Verify(lines Lines, with *contracts.Contracts, trust Trust) *Report {
	c := &check{trust: trust, contracts: with, report: &Report{}}
	for {
		line, err := lines.Next()
		if errors.Is(err, io.EOF) {
			c.close()
			return c.report
		}
		if err == nil {
			err = c.take(line)
		}
		if err != nil {
			c.report.Faults.add("%v. Nothing after it was looked at", err)
			return c.report
		}
	}
}

// take checks one line. An error says that nobody can follow the order of the lines.
func (c *check) take(line auditpackage.Line) error {
	started := c.report.Package.ID != ""
	switch {
	case c.ended:
		return errors.New("there are lines after the end")
	case started == (line.Package != nil):
		return errors.New("the first line, and only that one, has to say what the package is about")
	case line.Package != nil:
		return c.begin(*line.Package)
	case line.Checkpoint != nil:
		c.counted.Checkpoints++
		return c.checkpoint(line)
	case line.End != nil:
		c.ended = true
		if was := *line.End; was != c.counted {
			c.report.Faults.add("lines are missing: the package had %d checkpoints and %d entries, here are %d and %d",
				was.Checkpoints, was.Entries, c.counted.Checkpoints, c.counted.Entries)
		}
		return nil
	default:
		c.counted.Entries++
		return c.entry(line)
	}
}

// begin reads what the package is about.
func (c *check) begin(about auditpackage.Package) error {
	keys, err := ParseKeys(about.Keys)
	if err != nil {
		return fmt.Errorf("the keys in the package: %w", err)
	}
	c.report.Package, c.keys = about, keys
	c.compareKeys()
	c.openKnown()
	return nil
}

// enter returns the epoch that a line belongs to.
func (c *check) enter(number uint64) (*epoch, error) {
	expected := uint64(1)
	if c.now != nil {
		switch {
		case number == c.now.Number:
			return c.now, nil
		case number < c.now.Number:
			return nil, fmt.Errorf("epoch %d comes after epoch %d", number, c.now.Number)
		}
		c.leave()
		expected = c.now.Number + 1
	}
	if number > expected && (c.now != nil || c.report.Package.Selection.Everything()) {
		c.report.Faults.add("the epochs from %d to %d are missing", expected, number-1)
	}
	c.before = nil
	if number == expected {
		c.before = c.now
	}
	c.now = &epoch{
		Epoch: &Epoch{Number: number}, origin: checkpoint.Origin(c.report.Package.Installation, number),
	}
	c.report.Epochs = append(c.report.Epochs, c.now.Epoch)
	return c.now, nil
}

// leave looks at an epoch of which nothing more comes.
func (c *check) leave() {
	at := c.now
	if c.report.Package.Selection.Everything() && at.next < at.Size {
		c.missing(at, at.Size)
	}
	if c.before != nil && at.Restore == nil && !at.unread {
		c.report.Faults.add("epoch %d: the system.restore with which it has to begin is missing", at.Number)
	}
	if !at.gap.IsZero() {
		at.Gaps.add("since %s, without an end in this package", at.gap)
	}
	c.sum(at)
}

// close looks at the package when its last line was read.
func (c *check) close() {
	if c.report.Package.ID == "" {
		c.report.Faults.add("the package is empty")
		return
	}
	if !c.ended {
		c.report.Faults.add("the package was cut off: the line that ends it is missing")
	}
	if c.now != nil {
		c.leave()
		if c.now.Lost > 0 {
			c.report.Faults.add("epoch %d: %d checkpoints are said to be lost, but no restore says so", c.now.Number,
				c.now.Lost)
		}
	}
	c.lookForKnown()
	c.conclude()
}
