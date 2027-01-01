// Commands change the book. They travel through the replicated log, so their form stays readable for
// the next version of K14.

package halts

import (
	"encoding/json/jsontext"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ErrNoMajority is returned while nobody can know whether a book is current, and when a command has not
// reached a majority of the nodes.
var ErrNoMajority = errors.New("no majority of the nodes confirms the halts")

// Form is the form of the commands. Since the first one, whoever confirms or releases a halt says which
// revision they have seen. Without a form, the command is from before.
const Form = 1

// Purpose is the purpose of everything that K14 does by itself.
const Purpose = "system.halt"

// Command is one change of the book. One part is set besides the time; without any, only what is due
// by then happens.
type Command struct {
	// At is set by the leader. The book never goes back in time.
	At wire.Timestamp `json:"at"`
	// Form is set by the leader to the form that this version writes.
	Form    int      `json:"form,omitzero"`
	Found   *Found   `json:"found,omitzero"`
	Order   *Order   `json:"order,omitzero"`
	Confirm *Confirm `json:"confirm,omitzero"`
	Approve *Approve `json:"approve,omitzero"`
	Signal  *Signal  `json:"signal,omitzero"`
	Anomaly *Anomaly `json:"anomaly,omitzero"`
	Roles   *Roles   `json:"roles,omitzero"`
	Sent    *Sent    `json:"sent,omitzero"`
	// Late says that K13 takes entries again after some had to wait.
	Late *Origin `json:"late,omitzero"`
}

// Origin is the run in which something happens, and for what purpose.
type Origin struct {
	Run     wire.ID `json:"run"`
	Purpose string  `json:"purpose"`
}

// Authority says why a halt may be ordered.
type Authority string

// The kinds of authority of the evidence type k14.halt.
const (
	ByDecision Authority = "decision"
	ByRole     Authority = "cached_role"
	ByRule     Authority = "rule"
	ByWatcher  Authority = "watcher"
)

// Cause is who or what brings a change about, and what allows it.
type Cause struct {
	Origin
	Principal wire.Pseudonym `json:"principal"`
	Authority Authority      `json:"authority"`
	// Area is where the person acts, and Decision the decision of K03; for a remembered role it is
	// the one the role was taken from.
	Area     wire.Area `json:"area,omitzero"`
	Decision wire.ID   `json:"decision,omitzero"`
}

// Order asks for a halt. Its scope, target and reason have the form of the contract.
type Order struct {
	// ID names the halt if the order makes a new one.
	ID wire.ID `json:"id"`
	// Key tells a repeat from a new order; it holds the caller, the person and their key. Content is
	// the hash of the order.
	Key       string    `json:"key"`
	Content   wire.Hash `json:"content"`
	Scope     Scope     `json:"scope"`
	Target    string    `json:"target,omitzero"`
	Effect    Effect    `json:"effect"`
	Reason    Reason    `json:"reason"`
	ReviewRef string    `json:"review_ref,omitzero"`
	// Revoke says that K19 belongs to the installation and has open action tokens to revoke.
	Revoke bool  `json:"revoke,omitzero"`
	Cause  Cause `json:"cause"`
}

// Confirm is the consent of the second person to a halt.
type Confirm struct {
	Halt wire.ID `json:"halt"`
	// Revision is the one that the person has seen.
	Revision int   `json:"revision,omitzero"`
	Cause    Cause `json:"cause"`
}

// Approve is a person's consent to a release.
type Approve struct {
	Halt wire.ID `json:"halt"`
	// Revision is the one that the person has seen.
	Revision int      `json:"revision,omitzero"`
	Approval Approval `json:"approval"`
	// Before are the approvals the person has seen. The statement covers them, so nothing else may
	// have happened in between.
	Before  []Approval `json:"before,omitzero"`
	Minutes int        `json:"minutes"`
	// Statement and StatementHash are set when no further person is needed.
	Statement     jsontext.Value `json:"statement,omitzero"`
	StatementHash wire.Hash      `json:"statement_hash,omitzero"`
	Cause         Cause          `json:"cause"`
}

// outdated reports whether the person behind a command has seen something else than the halt as it is now. A
// command from before there were revisions does not say what they have seen; it means what it meant then.
func (c *Command) outdated(record *Record, seen int) bool {
	return c.Form > 0 && record.Changes != seen
}

// Fault is why the book refuses a command, as a reason of the error catalogue.
type Fault string

// The faults of commands.
const (
	Unknown      Fault = "invalid.not_found"
	WrongState   Fault = "conflict.halt_state"
	Changed      Fault = "conflict.halt_changed"
	SamePerson   Fault = "conflict.same_person"
	LimitReached Fault = "conflict.halt_limit"
	KeyReused    Fault = "conflict.idempotency"
)

// Error implements error.
func (f Fault) Error() string {
	return "the book of halts refuses the command: " + string(f)
}

// Outcome is what a command has led to: the halt it is about, or a fault.
type Outcome struct {
	Halt  Halt  `json:"halt,omitzero"`
	Fault Fault `json:"fault,omitzero"`
}
