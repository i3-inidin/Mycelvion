// What came out of a check.

package verification

import (
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/auditpackage"
)

// Result is what came out in one word.
type Result int

const (
	// NotValid means that something is wrong with the package. It is the first one, so that a result that
	// somebody forgot to set does not look like a good one.
	NotValid Result = iota
	// Incomplete means that nothing was wrong, but that something could not be checked.
	Incomplete
	// Valid means that every check was made and nothing was wrong.
	Valid
)

// Report says what was checked and what came out (K13 LLD 5.3).
type Report struct {
	Package auditpackage.Package
	// Keys are those the package is signed with.
	Keys   []Key
	Epochs []*Epoch
	// Faults are what is wrong with the package.
	Faults List
	// Unchecked is what this program could not check with what it was given.
	Unchecked List
	// Limits are what a package like this one never shows. They do not change the result.
	Limits List
}

// Key is a key that signs checkpoints.
type Key struct {
	Name, Algorithm, Thumbprint string
}

// Epoch says what the package has of an epoch.
type Epoch struct {
	Number uint64
	// Checkpoints are those that the tree still leads to, and Size is the number of entries of the last one.
	Checkpoints int
	Size        uint64
	// Lost are the checkpoints about entries that a restore has lost.
	Lost int
	// Entries stand from FirstEntry to LastEntry, in so many Ranges without a gap.
	Entries, Ranges       int
	FirstEntry, LastEntry uint64
	Stamps                Stamps
	// Gaps are the times without a time stamp, as the evidence chain names them.
	Gaps List
	// Restore is what the first entry says, if the epoch began after a loss.
	Restore *Restore
}

// Stamps are the time stamps of an epoch.
type Stamps struct {
	Count int
	// Size is the number of entries that existed, by the word of an authority, at the time Last.
	Size uint64
	// First and Last are the times of the authorities. They are zero as long as no time stamp was checked.
	First, Last time.Time
	// Authorities are the names in the certificates.
	Authorities []string
}

// Result returns the result in one word.
func (r *Report) Result() Result {
	switch {
	case len(r.Faults.Texts) > 0:
		return NotValid
	case len(r.Unchecked.Texts) > 0:
		return Incomplete
	default:
		return Valid
	}
}

// List is a list of sentences with an end: a package with a million faults has a short report too.
type List struct {
	Texts []string
	// More is how many sentences did not fit.
	More int
}

// add adds a sentence.
func (l *List) add(format string, values ...any) {
	const enough = 100
	if len(l.Texts) == enough {
		l.More++
		return
	}
	l.Texts = append(l.Texts, fmt.Sprintf(format, values...))
}
