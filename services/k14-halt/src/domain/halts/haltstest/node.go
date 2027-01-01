// Package haltstest plays a node of K14 for the tests of what works on one: it keeps the real book, but
// alone and without a log.
package haltstest

import (
	"context"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// person is who orders and releases halts, and another the one who has to agree to some of that.
const (
	person  = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	another = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp42")
)

// Node is a node of a cluster in which nothing has happened yet. It leads until the test says otherwise.
type Node struct {
	mu   sync.Mutex
	book halts.Book
	// term is the one in which the node leads, or zero, and alone says that there is no majority.
	term  uint64
	alone bool
	// commands counts what was carried out, and changed is closed with the next command.
	commands int
	changed  chan struct{}
}

// New returns the leader of a new cluster.
func New() *Node {
	made := &Node{term: 1, changed: make(chan struct{})}
	made.book.Apply(halts.Command{
		At: wire.Now(), Form: halts.Form, Found: &halts.Found{ID: wire.NewID(), Origin: Origin()},
	})
	return made
}

// Origin returns a new run in which K14 does something by itself.
func Origin() halts.Origin {
	return halts.Origin{Run: wire.NewID(), Purpose: halts.Purpose}
}

// Leads returns the term in which the node leads, or zero.
func (n *Node) Leads() uint64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.term
}

// Lead lets the node lead in a term from now on, or not at all in term zero.
func (n *Node) Lead(term uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.term = term
}

// Isolate takes the majority from the node, or gives it back.
func (n *Node) Isolate(alone bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.alone = alone
}

// Read gives the book to a function, as the real node does.
func (n *Node) Read(_ context.Context, read func(book *halts.Book)) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.alone {
		return halts.ErrNoMajority
	}
	read(&n.book)
	return nil
}

// Propose carries out a command, as the real node does.
func (n *Node) Propose(_ context.Context, command halts.Command) (halts.Outcome, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.alone {
		return halts.Outcome{}, halts.ErrNoMajority
	}
	n.commands++
	command.At, command.Form = wire.Now(), halts.Form
	outcome := n.book.Apply(command)
	close(n.changed)
	n.changed = make(chan struct{})
	return outcome, nil
}

// Changed returns a channel that is closed with the next command.
func (n *Node) Changed() <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.changed
}

// Commands returns how many commands were carried out.
func (n *Node) Commands() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.commands
}

// Order halts something for a person. K19 belongs to the installation.
func (n *Node) Order(t *testing.T, scope halts.Scope, target string) halts.Halt {
	t.Helper()
	return n.carryOut(t, order(scope, target))
}

// Confirm lets another person confirm a halt of the installation.
func (n *Node) Confirm(t *testing.T, id wire.ID) halts.Halt {
	t.Helper()
	return n.carryOut(t, confirm(n.Halt(id)))
}

// Release lets a person release a halt. Its observation begins, unless a second person has to agree.
func (n *Node) Release(t *testing.T, id wire.ID, minutes int) halts.Halt {
	t.Helper()
	return n.carryOut(t, approve(n.Halt(id), person, minutes, wire.Now()))
}

// order is the order of a person for a halt with action tokens.
func order(scope halts.Scope, target string) halts.Command {
	id := wire.NewID()
	return halts.Command{Order: &halts.Order{
		ID: id, Key: string(id), Scope: scope, Target: target, Effect: halts.Stop,
		Reason: halts.Reason{Code: "incident", Text: "offers go out twice"}, Revoke: true, Cause: cause(person),
	}}
}

// confirm is the consent of the second person to a halt.
func confirm(halt halts.Halt) halts.Command {
	return halts.Command{Confirm: &halts.Confirm{Halt: halt.ID, Revision: halt.Revision, Cause: cause(another)}}
}

// approve is somebody's consent to the release of a halt. The last one has a signed statement.
func approve(halt halts.Halt, author wire.Pseudonym, minutes int, at wire.Timestamp) halts.Command {
	consent := &halts.Approve{
		Halt: halt.ID, Revision: halt.Revision, Before: halt.Approvals(), Minutes: minutes, Cause: cause(author),
		Approval: halts.Approval{Author: author, Justification: "it works", Approved: at},
	}
	if len(consent.Before)+1 == halt.Consents() {
		consent.Statement = []byte(`{}`)
		consent.StatementHash = wire.SHA256(consent.Statement)
	}
	return halts.Command{Approve: consent}
}

// cause is a person with a decision of K03.
func cause(author wire.Pseudonym) halts.Cause {
	return halts.Cause{
		Origin: halts.Origin{Run: wire.NewID(), Purpose: "operations"}, Principal: author,
		Authority: halts.ByDecision, Area: "default", Decision: wire.NewID(),
	}
}

// carryOut carries out a command that the book has to take.
func (n *Node) carryOut(t *testing.T, command halts.Command) halts.Halt {
	t.Helper()
	outcome, err := n.Propose(t.Context(), command)
	if err != nil || outcome.Fault != "" {
		t.Fatal(outcome.Fault, err)
	}
	return outcome.Halt
}

// Halt returns a halt as it is now, also while there is no majority.
func (n *Node) Halt(id wire.ID) halts.Halt {
	n.mu.Lock()
	defer n.mu.Unlock()
	found, _ := n.book.Halt(id)
	return found
}

// Newest returns the halt that has come last, also while there is no majority.
func (n *Node) Newest() halts.Halt {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.book.Halts("", 1)[0]
}

// Signalled returns where the halt for a missing component stands, also while there is no majority.
func (n *Node) Signalled(reason halts.Code) halts.Phase {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.book.Signalled(reason)
}
