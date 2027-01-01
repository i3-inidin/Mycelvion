package halts

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Two people and an agent that the tests use.
var (
	anna  = wire.Pseudonym("p-" + strings.Repeat("a", 26))
	bert  = wire.Pseudonym("p-" + strings.Repeat("b", 26))
	agent = "a-" + strings.Repeat("c", 26)
)

// fixture plays the log of a cluster. Every command goes to a node that has been running all the time
// and to one that was restored from a snapshot just before; both must have the same book afterwards.
type fixture struct {
	*testing.T
	book Book
	now  time.Time
}

// newFixture returns the book of a new cluster.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{T: t, now: time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)}
	f.apply(Command{Found: &Found{ID: wire.NewID(), Origin: origin()}})
	return f
}

func origin() Origin {
	return Origin{Run: wire.NewID(), Purpose: "operations"}
}

// cause is a person whom K03 has allowed what they do.
func cause(person wire.Pseudonym) Cause {
	return Cause{
		Origin: origin(), Principal: person, Authority: ByDecision, Area: "sales", Decision: wire.NewID(),
	}
}

// encode returns the form in which a value travels through the log.
func (f *fixture) encode(value any) string {
	f.Helper()
	text, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		f.Fatal(err)
	}
	return string(text)
}

// apply gives a command to both nodes.
func (f *fixture) apply(command Command) Outcome {
	f.Helper()
	command.At, command.Form = wire.At(f.now), Form
	var restored Book
	var received Command
	if err := json.Unmarshal([]byte(f.encode(&f.book)), &restored); err != nil {
		f.Fatal("read the snapshot:", err)
	}
	if err := json.Unmarshal([]byte(f.encode(command)), &received); err != nil {
		f.Fatal("read the command:", err)
	}
	outcome := f.book.Apply(command)
	if other := restored.Apply(received); f.encode(other) != f.encode(outcome) {
		f.Fatalf("outcome %s, after a restore %s", f.encode(outcome), f.encode(other))
	}
	if running, other := f.encode(&f.book), f.encode(&restored); running != other {
		f.Fatalf("book\n%s\nafter a restore\n%s", running, other)
	}
	return outcome
}

// later lets time pass and what is due happen.
func (f *fixture) later(passed time.Duration) {
	f.Helper()
	f.now = f.now.Add(passed)
	f.apply(Command{})
}

// newOrder returns an order of the installation or of a target.
func newOrder(person wire.Pseudonym, scope Scope, target string) Order {
	return Order{
		ID: wire.NewID(), Key: "k01/" + string(wire.NewID()), Content: wire.SHA256([]byte(target)),
		Scope: scope, Target: target, Effect: Stop,
		Reason: Reason{Code: "incident", Text: "it sends offers twice"},
		Revoke: true, Cause: cause(person),
	}
}

// order orders a halt, which must succeed.
func (f *fixture) order(person wire.Pseudonym, scope Scope, target string) Halt {
	f.Helper()
	order := newOrder(person, scope, target)
	return f.halted(f.apply(Command{Order: &order}))
}

// installation halts the installation with two people.
func (f *fixture) installation() Halt {
	f.Helper()
	pending := f.order(anna, Installation, "")
	return f.halted(f.apply(Command{Confirm: &Confirm{
		Halt: pending.ID, Revision: pending.Revision, Cause: cause(bert),
	}}))
}

// approve lets a person agree to the release of a halt, with a statement if nobody else has to.
func (f *fixture) approve(person wire.Pseudonym, halt wire.ID, minutes int) Outcome {
	f.Helper()
	current, _ := f.book.Halt(halt)
	approve := Approve{
		Halt: halt, Revision: current.Revision, Before: current.Approvals(), Minutes: minutes, Cause: cause(person),
		Approval: Approval{Author: person, Justification: "the offers are corrected", Approved: wire.At(f.now)},
	}
	if len(approve.Before)+1 == current.Consents() {
		approve.Statement = jsontext.Value(`{"payload":"signed"}`)
		approve.StatementHash = wire.SHA256(approve.Statement)
	}
	return f.apply(Command{Approve: &approve})
}

// halted returns the halt of an outcome that must not be a fault.
func (f *fixture) halted(outcome Outcome) Halt {
	f.Helper()
	if outcome.Fault != "" {
		f.Fatal(outcome.Fault)
	}
	return outcome.Halt
}

// refused checks that a command was refused for a reason.
func (f *fixture) refused(outcome Outcome, fault Fault) {
	f.Helper()
	if outcome.Fault != fault {
		f.Errorf("fault %q, want %q", outcome.Fault, fault)
	}
}

// phase checks where a halt stands.
func (f *fixture) phase(id wire.ID, want Phase) Halt {
	f.Helper()
	halt, known := f.book.Halt(id)
	if !known || halt.State != want {
		f.Errorf("state %q, want %q", halt.State, want)
	}
	return halt
}

// waiting returns which changes wait for K13 and which events for the transport.
func (f *fixture) waiting() (changes, events []string) {
	for _, entry := range f.book.Journal {
		kind, _ := entry.Content()
		switch {
		case entry.Halt != nil:
			kind += " " + entry.Halt.Change
		case entry.Release != nil:
			kind += " " + entry.Release.Change
		}
		changes = append(changes, kind)
	}
	for _, event := range f.book.Events {
		events = append(events, event.Kind)
	}
	return changes, events
}

// left checks what waits for K13 and for the transport, and takes it away.
func (f *fixture) left(changes, events []string) (entries []Entry) {
	f.Helper()
	foundChanges, foundEvents := f.waiting()
	if !slices.Equal(foundChanges, changes) {
		f.Errorf("journal %q, want %q", foundChanges, changes)
	}
	if !slices.Equal(foundEvents, events) {
		f.Errorf("events %q, want %q", foundEvents, events)
	}
	entries, f.book.Journal, f.book.Events = f.book.Journal, nil, nil
	return entries
}
