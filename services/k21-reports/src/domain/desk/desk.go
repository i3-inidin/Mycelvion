// Package desk has what K21 does with signals, what people do with incidents and rules, and who may do
// it (K21 LLD 2 to 2.4). It reads and writes nothing itself; Access, Records, Book and Ledger do that.
package desk

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
)

// Action is something K03 decides about.
type Action string

// The actions on incidents and rules (contract k03.policy-schema.v1).
const (
	Read   Action = "incident.read"
	Manage Action = "incident.manage"
)

// Access asks K03 what the person behind the call may do.
type Access interface {
	// RequireRules returns nil when the person may do something with the rules of the installation,
	// otherwise a Denial.
	RequireRules(ctx context.Context, action Action) error
	// Require returns nil when the person may do something with an incident, otherwise a Denial.
	Require(ctx context.Context, action Action, about Matter) error
	// Readable says for each incident whether the person may read it.
	Readable(ctx context.Context, all []Matter) ([]bool, error)
}

// Records is what K21 keeps, for reading.
type Records interface {
	// RulesInForce returns the rules that count or watch now, by their ID.
	RulesInForce(ctx context.Context) ([]rules.InForce, error)
	// Incidents returns the incidents that a filter lets through, the newest first.
	Incidents(ctx context.Context, filter Filter) ([]incidents.Incident, error)
	// Incident returns an incident with its newest signals, at most count, or nil.
	Incident(ctx context.Context, id wire.ID, count int) (*Detail, error)
	// Obligations returns a page of obligations with what their incidents say, by the day they are due.
	Obligations(ctx context.Context, page Page) ([]obligations.Obligation, error)
}

// Book is what K21 keeps, inside of one change by a person. Everything a change writes takes effect
// together, and only when it is in the evidence chain.
type Book interface {
	Ledger
	// LatestRule returns the last version of a rule, which nobody else can change before this change has
	// ended, or nil if there never was one.
	LatestRule(ctx context.Context, id string) (*rules.InForce, error)
	// BeginRule proves a version of a rule and brings it into force in the place of the one before.
	BeginRule(ctx context.Context, begins rules.InForce) error
	// Prove proves what a person has done with an incident, keeps it and returns it with its proof.
	Prove(ctx context.Context, incident incidents.Incident, change incidents.Change) (incidents.Incident, error)
	// Author keeps who has written the note of an incident; nobody has when by is empty.
	Author(ctx context.Context, incident wire.ID, by wire.Pseudonym) error
}

// Desk applies the rules about who may do what.
type Desk struct {
	access  Access
	records Records
	intake  *Intake
}

// New returns the desk.
func New(access Access, records Records, intake *Intake) *Desk {
	return &Desk{access: access, records: records, intake: intake}
}

// Denial says that K03 does not let the person behind the call do something.
type Denial struct {
	// Evidence is the entry in which K03 recorded its decision.
	Evidence wire.EvidenceRef
}

// Error implements error.
func (d *Denial) Error() string { return "k03 denies it" }

// Reason is the <class>.<reason> of an error in the catalogue of K21.
type Reason string

// The reasons.
const (
	NotFound    Reason = "invalid.not_found"
	NoAgent     Reason = "invalid.no_agent"
	InvalidRule Reason = "invalid.rule"
	RuleExists  Reason = "conflict.rule_exists"
	WrongState  Reason = "conflict.state"
)

// Refusal is the answer to a request that the rules do not allow. The detail is for the caller.
type Refusal struct {
	Reason Reason
	Detail string
}

// Error implements error.
func (r *Refusal) Error() string { return r.Detail }
