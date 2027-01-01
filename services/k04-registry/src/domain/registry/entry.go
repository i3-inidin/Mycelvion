// Entries: what is registered, under which name others use it, and who answers for it (K04 LLD 2 and
// 2.3).

package registry

import (
	"cmp"
	"regexp"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Kind is what an entry stands for.
type Kind string

// The kinds.
const (
	Agent          Kind = "agent"
	Tool           Kind = "tool"
	Skill          Kind = "skill"
	KnowledgeSpace Kind = "knowledge_space"
	Model          Kind = "model"
	App            Kind = "app"
	Workflow       Kind = "workflow"
)

// Kinds returns every kind there is.
func Kinds() []Kind {
	return []Kind{Agent, Tool, Skill, KnowledgeSpace, Model, App, Workflow}
}

// Risk says how much an entry can do wrong. It decides who admits it, and for how long.
type Risk string

// The risk classes.
const (
	Minimal Risk = "minimal"
	Limited Risk = "limited"
	High    Risk = "high"
)

// EntryState says whether an entry can still be used.
type EntryState string

// The states of an entry.
const (
	Active  EntryState = "active"
	Retired EntryState = "retired"
)

// Installation is the area of models that every area may ask for. No area has this name.
const Installation wire.Area = "installation"

// skillName is the form of the name of a skill (SkillName in the contract).
var skillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// maxSkillName is the length of the longest name of a skill.
const maxSkillName = 64

// toolName is the form of the ID of a tool in K11, with which K20 guards it and a halt names it. Whoever
// halts a tool could take the ID of its entry for it, and that would stop nothing. So no tool has a name
// of the form idForm, and K14 can refuse such a halt (K04 LLD 2.3).
var (
	toolName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
	idForm   = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
)

// Entry is something registered (Entry in the contract).
type Entry struct {
	ID          wire.ID        `json:"id"`
	Kind        Kind           `json:"kind"`
	Subject     string         `json:"subject"`
	Name        string         `json:"name"`
	Area        wire.Area      `json:"area"`
	Owner       wire.Pseudonym `json:"owner"`
	Responsible wire.Pseudonym `json:"responsible"`
	Purpose     string         `json:"purpose"`
	Risk        Risk           `json:"risk_class"`
	CostRef     string         `json:"cost_ref,omitzero"`
	State       EntryState     `json:"state"`
	Created     wire.Timestamp `json:"created"`
}

// NewEntry is what somebody wants to register (EntryNew in the contract).
type NewEntry struct {
	Kind        Kind           `json:"kind"`
	Subject     string         `json:"subject"`
	Name        string         `json:"name"`
	Area        wire.Area      `json:"area"`
	Owner       wire.Pseudonym `json:"owner"`
	Responsible wire.Pseudonym `json:"responsible"`
	Purpose     string         `json:"purpose"`
	Risk        Risk           `json:"risk_class"`
	CostRef     string         `json:"cost_ref"`
}

// entry returns the entry that a request asks for.
func (n NewEntry) entry() (Entry, error) {
	made := Entry{
		ID: wire.NewID(), Kind: n.Kind, Subject: n.Subject, Name: n.Name, Area: n.Area, Owner: n.Owner,
		Responsible: n.Responsible, Purpose: n.Purpose, Risk: n.Risk, CostRef: n.CostRef,
		State: Active, Created: wire.Now(),
	}
	switch {
	case n.Kind == Agent && n.Subject != "":
		return Entry{}, refuse(InvalidRequest, "subject: that of an agent is the ID of its entry")
	case n.Kind == Agent:
		made.Subject = string(made.ID)
	case n.Subject == "":
		return Entry{}, refuse(InvalidRequest, "subject: only an agent has none")
	case n.Kind == Skill && (len(n.Subject) > maxSkillName || !skillName.MatchString(n.Subject)):
		return Entry{}, refuse(InvalidRequest, "subject: not the name of a skill")
	case n.Kind == Tool && (!toolName.MatchString(n.Subject) || idForm.MatchString(n.Subject)):
		return Entry{}, refuse(InvalidRequest, "subject: not the ID of a tool")
	}
	if n.Area == Installation && n.Kind != Model {
		return Entry{}, refuse(InvalidRequest, "area: only models can belong to the installation")
	}
	return made, made.checkPeople()
}

// checkPeople refuses an entry for which no person answers.
func (e Entry) checkPeople() error {
	if !e.Owner.IsPerson() || !e.Responsible.IsPerson() {
		return refuse(InvalidRequest, "owner and responsible must be people")
	}
	return nil
}

// EntryChange is what somebody wants to change about an entry; what is empty stays as it is
// (EntryChange in the contract).
type EntryChange struct {
	Name        string         `json:"name"`
	Owner       wire.Pseudonym `json:"owner"`
	Responsible wire.Pseudonym `json:"responsible"`
	Purpose     string         `json:"purpose"`
	Risk        Risk           `json:"risk_class"`
	CostRef     string         `json:"cost_ref"`
	State       EntryState     `json:"state"`
}

// with returns the entry after a change.
func (e Entry) with(change EntryChange) Entry {
	e.Name = cmp.Or(change.Name, e.Name)
	e.Owner = cmp.Or(change.Owner, e.Owner)
	e.Responsible = cmp.Or(change.Responsible, e.Responsible)
	e.Purpose = cmp.Or(change.Purpose, e.Purpose)
	e.Risk = cmp.Or(change.Risk, e.Risk)
	e.CostRef = cmp.Or(change.CostRef, e.CostRef)
	e.State = cmp.Or(change.State, e.State)
	return e
}

// Event is what happens to an entry, as evidence and events call it.
type Event string

// The events of an entry.
const (
	Registered   Event = "registered"
	VersionAdded Event = "version_added"
	Changed      Event = "changed"
	Retirement   Event = "retired"
)
