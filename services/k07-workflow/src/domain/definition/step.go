// Steps: what a workflow does one after another, and where a run goes on.

package definition

import (
	"path"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Kind is what a step does (K07 LLD 2).
type Kind string

// The kinds of steps.
const (
	AgentStep     Kind = "agent"
	ActionStep    Kind = "action"
	TaskStep      Kind = "task"
	ConditionStep Kind = "condition"
	WaitStep      Kind = "wait"
	NotifyStep    Kind = "notify"
	CampaignStep  Kind = "campaign"
)

// End is where a run goes that has nothing left to do.
const End = "end"

// Step is one step. Its kind says which of the members it has.
type Step struct {
	ID   string `json:"id"`
	Kind Kind   `json:"kind"`

	// Next is the step after it, and never empty. A condition goes on with Then or Else instead, and a task
	// or a wait whose time is over with Else; without Else the run fails then.
	Next string `json:"next"`
	Then string `json:"then"`
	Else string `json:"else"`
	// Timeout is how long it takes at most; 0 is as long as the run.
	Timeout Span `json:"timeout"`

	// DataClass is the highest one of what goes into the step. Only agents and actions have one (K07 LLD 8.1).
	DataClass string `json:"data_class"`

	// Input is what an agent gets as its task, and Extracts the schema of what it answers. Without a schema
	// the answer is a text.
	Input    Expression `json:"input"`
	Extracts Reference  `json:"extraction_schema"`

	// ActionType, Tool and Target say which action K11 gets, and Params are its parameters.
	ActionType string     `json:"action_type"`
	Tool       string     `json:"tool"`
	Target     string     `json:"target"`
	Params     Expression `json:"params"`

	// Assignee gets the task. Shows names the results that the person sees for it, and Preview the later
	// action whose parameters they see. They fill in the Form and choose one of the Outcomes.
	Assignee People    `json:"assignee"`
	Shows    []string  `json:"shows"`
	Preview  string    `json:"preview"`
	Form     Reference `json:"form"`
	Outcomes []string  `json:"outcomes"`
	Decision *Decision `json:"decision"`

	// When is what a condition asks.
	When Expression `json:"when"`

	// Duration is how long a wait lasts that waits for no event. Filter says which event ends the others.
	Duration Span       `json:"duration"`
	Filter   Expression `json:"filter"`

	// Template is the text of a message or a campaign, Values has an expression for each place in it.
	Template string                 `json:"template"`
	Values   map[string]*Expression `json:"values"`

	// MemberTask is what each person confirms who gets the message of a campaign.
	MemberTask MemberTask `json:"member_task"`
	Reminders  []Span     `json:"reminders"`
	Deadline   Span       `json:"deadline"`

	// place is the JSON pointer of the step.
	place string
}

// People says who gets something: one person, the members of a group, or the person of the run.
type People struct {
	Person    wire.Pseudonym `json:"person"`
	Group     string         `json:"group"`
	RunPerson bool           `json:"run_person"`
}

// Decision has the rules for a task in which somebody decides (K07 LLD 3.1).
type Decision struct {
	// BindsTo names the parts that must not change until the decision: definition, inputs, outputs, preview.
	BindsTo []string `json:"binds_to"`
	// FourEyes keeps the person of the run and everybody who has decided in it before from deciding.
	FourEyes       bool `json:"four_eyes"`
	ReasonRequired bool `json:"reason_required"`
}

// MemberTask is the confirmation that a campaign asks for.
type MemberTask struct {
	Form Reference `json:"form"`
	// RecordTo is the action that hands the confirmations to another system, if there is one.
	RecordTo *Record `json:"record_to"`
}

// Record is what the checks need of that action.
type Record struct {
	DataClass string `json:"data_class"`
}

// Reference points to a schema or a form in the definition, e.g. #/forms/review.
type Reference struct {
	Pointer string `json:"$ref"`
}

// Name returns the name of what it points to, and nothing when there is no reference.
func (r Reference) Name() string {
	if r.Pointer == "" {
		return ""
	}
	return path.Base(r.Pointer)
}

// way is one way from a step to the next one.
type way struct {
	// member is the one that names it, to the step or the end.
	member, to string
	// done says that the step has done its work on this way, so that its results are there.
	done bool
}

// ways returns all ways out of a step.
func (s *Step) ways() []way {
	switch {
	case s.Kind == ConditionStep:
		return []way{{"then", s.Then, true}, {"else", s.Else, true}}
	case s.Else != "":
		return []way{{"next", s.Next, true}, {"else", s.Else, false}}
	}
	return []way{{"next", s.Next, true}}
}
