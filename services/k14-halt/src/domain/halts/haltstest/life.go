// Everything that can happen to halts, for the tests of what K14 tells others about it.

package haltstest

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// life plays the log of a cluster with a clock of its own.
type life struct {
	*testing.T
	book halts.Book
	now  time.Time
}

// Life returns the entries and the events of a cluster in which every kind of change has happened. The
// entries had to wait for K13 all the time, so a mark stands before them.
func Life(t *testing.T) ([]halts.Entry, []halts.Event) {
	t.Helper()
	l := &life{T: t, now: time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)}
	l.apply(halts.Command{Found: &halts.Found{ID: wire.NewID(), Origin: Origin()}})
	l.apply(order(halts.Installation, ""))
	l.pass(10 * time.Minute) // nobody has confirmed the order
	halt := l.apply(order(halts.Installation, "")).ID
	l.apply(halts.Command{Confirm: &halts.Confirm{Halt: halt, Cause: cause(another)}})
	l.agree(halt, person)
	l.pass(10 * time.Minute) // nobody else has agreed to the release
	l.agree(halt, person)
	l.agree(halt, another)
	l.apply(order(halts.Tool, "mail-gateway")) // brings the halt of the installation back
	l.agree(halt, person)
	l.agree(halt, another)
	l.pass(15 * time.Minute) // nothing has disturbed the observation
	missing := halts.Signal{
		ID: wire.NewID(), Reason: halts.EvidenceMissing, Effect: halts.Stop, Missing: true, Origin: Origin(),
	}
	l.apply(halts.Command{Signal: &missing})
	l.apply(halts.Command{Signal: &halts.Signal{Reason: missing.Reason, Minutes: 15, Origin: Origin()}})
	l.apply(halts.Command{Late: new(Origin())})
	return l.book.Journal, l.book.Events
}

// apply carries out a command that the book has to take, a second after the one before.
func (l *life) apply(command halts.Command) halts.Halt {
	l.Helper()
	l.now = l.now.Add(time.Second)
	command.At = wire.At(l.now)
	outcome := l.book.Apply(command)
	if outcome.Fault != "" {
		l.Fatal(outcome.Fault)
	}
	return outcome.Halt
}

// pass lets time pass and what is due happen.
func (l *life) pass(passed time.Duration) {
	l.Helper()
	l.now = l.now.Add(passed)
	l.apply(halts.Command{})
}

// agree is somebody's consent to the release of a halt.
func (l *life) agree(id wire.ID, author wire.Pseudonym) {
	l.Helper()
	current, _ := l.book.Halt(id)
	l.apply(approve(current, author, 15, wire.At(l.now)))
}
