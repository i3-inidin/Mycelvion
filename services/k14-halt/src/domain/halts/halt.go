// Package halts holds the rules of the kill switch (K14 LLD 2 and 3): what a halt is, who has to
// agree, and when it ends. Every node of K14 keeps the same book and changes it by the same commands
// in the same order, so nothing here asks for the time, for chance or for another component.
package halts

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Scope is what a halt covers.
type Scope string

// The scopes of k14.halt.v1.
const (
	Installation Scope = "installation"
	Area         Scope = "area"
	Agent        Scope = "agent"
	Tool         Scope = "tool"
	ActionType   Scope = "action_type"
	Task         Scope = "task"
	Token        Scope = "token"
	Key          Scope = "key"
	// System is for halts by K14 itself, because a part of the trust kernel is missing.
	System Scope = "system"
)

// Orderable are the scopes a person can have a role for.
var Orderable = []Scope{Installation, Area, Agent, Tool, ActionType, Task, Token, Key}

// Effect is what a halt stops.
type Effect string

// The effects of k14.halt.v1.
const (
	Stop     Effect = "stop"
	ReadOnly Effect = "read_only"
)

// Code is the reason of a halt.
type Code string

// The reasons that only K14 itself gives.
const (
	EvidenceMissing Code = "evidence_missing"
	KeysUnavailable Code = "keys_unavailable"
	StateLost       Code = "state_lost"
)

// Phase is where a halt stands in its life.
type Phase string

// The phases of k14.halt.v1. Only an active halt and one in observation stop anything.
const (
	Pending     Phase = "pending"
	Active      Phase = "active"
	Observation Phase = "observation"
	Released    Phase = "released"
	Lapsed      Phase = "lapsed"
)

// The pseudonyms of those who order halts without being people.
const (
	Itself wire.Pseudonym = "s-k14"
	Rule   wire.Pseudonym = "s-k21"
)

// Halt is a halt with the people and texts behind it, as people see it.
type Halt struct {
	ID        wire.ID          `json:"id"`
	Scope     Scope            `json:"scope"`
	Target    string           `json:"target,omitzero"`
	Effect    Effect           `json:"effect"`
	Reason    Reason           `json:"reason"`
	ReviewRef string           `json:"review_ref,omitzero"`
	State     Phase            `json:"state"`
	Authors   []wire.Pseudonym `json:"authors"`
	Created   wire.Timestamp   `json:"created"`
	// Revision is another one whenever the halt has changed, also when somebody has agreed to its release.
	// Whoever confirms or releases a halt says which one they have seen. The book counts the changes instead
	// (Record.Changes), so it is empty there.
	Revision int `json:"revision,omitzero"`
	// Since is when the halt came into force, the last time if it has come back. Returned says why it did.
	Since            wire.Timestamp `json:"since,omitzero"`
	Returned         *Return        `json:"returned,omitzero"`
	ConfirmUntil     wire.Timestamp `json:"confirm_until,omitzero"`
	ObservationUntil wire.Timestamp `json:"observation_until,omitzero"`
	Released         wire.Timestamp `json:"released,omitzero"`
	Release          *Release       `json:"release,omitzero"`
	FollowUps        []FollowUp     `json:"follow_ups,omitzero"`
}

// Reason says why there is a halt: a code and the words of the person who ordered it.
type Reason struct {
	Code Code   `json:"code"`
	Text string `json:"text,omitzero"`
}

// Return says why a halt is in force again although its observation had begun.
type Return struct {
	Cause ReturnCause `json:"cause"`
	// Halt is the new halt that has disturbed the observation.
	Halt wire.ID `json:"halt,omitzero"`
	// Dimension and Subject are what an anomaly is about.
	Dimension Scope  `json:"dimension,omitzero"`
	Subject   string `json:"subject,omitzero"`
}

// ReturnCause is the kind of thing that ends an observation.
type ReturnCause string

// The causes of k14.halt.v1.
const (
	ByHalt    ReturnCause = "halt"
	ByAnomaly ReturnCause = "anomaly"
	BySignal  ReturnCause = "signal"
)

// Release is how people end a halt.
type Release struct {
	Approvals          []Approval     `json:"approvals"`
	ConfirmUntil       wire.Timestamp `json:"confirm_until,omitzero"`
	ObservationMinutes int            `json:"observation_minutes"`
	// Statement is the signed release (common.yaml, SignatureSet).
	Statement jsontext.Value `json:"statement,omitzero"`
}

// Approval is one person's consent to a release.
type Approval struct {
	Author        wire.Pseudonym `json:"author"`
	Justification string         `json:"justification"`
	Approved      wire.Timestamp `json:"approved"`
}

// FollowUp is what another component has to do because of a halt.
type FollowUp struct {
	Component string         `json:"component"`
	Done      wire.Timestamp `json:"done,omitzero"`
}

// InForce reports whether the halt stops anything now.
func (h *Halt) InForce() bool {
	return h.State == Active || h.State == Observation
}

// Over reports whether nothing can happen to the halt any more.
func (h *Halt) Over() bool {
	return h.State == Released || h.State == Lapsed
}

// needsTwo reports whether two people have to order and to release the halt.
func (h *Halt) needsTwo() bool {
	return h.Scope == Installation
}

// copied returns a halt that shares nothing with the book.
func (h *Halt) copied() Halt {
	made := *h
	made.Authors, made.FollowUps = slices.Clone(h.Authors), slices.Clone(h.FollowUps)
	if h.Release != nil {
		release := *h.Release
		release.Approvals = slices.Clone(release.Approvals)
		made.Release = &release
	}
	if h.Returned != nil {
		made.Returned = new(*h.Returned)
	}
	return made
}

// same reports whether two approvals are one and the same, given once.
func (a Approval) same(other Approval) bool {
	return a.Author == other.Author && a.Approved.Equal(other.Approved.Time)
}
