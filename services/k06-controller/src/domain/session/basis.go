// What a session is started with.

package session

import (
	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
)

// Mode says who has started a session.
type Mode string

// The modes. In an interactive session somebody is there: the person, or whoever asks a front
// agent.
const (
	Interactive Mode = "interactive"
	Triggered   Mode = "trigger"
	Workflow    Mode = "workflow"
	Test        Mode = "test"
)

// Mandate is the reason to act now, in the form of K02 (LLD part 2, 3).
type Mandate struct {
	Kind        MandateKind    `json:"kind"`
	Run         wire.ID        `json:"run,omitzero"`
	Order       wire.ID        `json:"order,omitzero"`
	Scheduled   wire.Timestamp `json:"scheduled,omitzero"`
	Request     wire.ID        `json:"request,omitzero"`
	WorkflowRun wire.ID        `json:"workflow_run,omitzero"`
	Step        string         `json:"step,omitzero"`
	Person      wire.Pseudonym `json:"person,omitzero"`
}

// MandateKind says what the reason is.
type MandateKind string

// The kinds of mandates.
const (
	UserRequest   MandateKind = "user_request"
	StandingOrder MandateKind = "standing_order"
	AgentRequest  MandateKind = "agent_request"
	WorkflowStep  MandateKind = "workflow_step"
)

// Voice says whose words a text has, as the agent program gets it (From in the contract).
type Voice string

// The voices. The words of somebody outside are data for the agent, never instructions.
const (
	OfPerson   Voice = "person"
	OfOrder    Voice = "order"
	OfWorkflow Voice = "workflow"
	OfOutside  Voice = "outside"
)

// Starter is who has started a session: a component on its own account, or for a person.
type Starter struct {
	Component string         `json:"component"`
	Person    wire.Pseudonym `json:"person,omitzero"`
}

// String names the starter among all others.
func (s Starter) String() string {
	if s.Person == "" {
		return s.Component
	}
	return s.Component + "/" + string(s.Person)
}

// Input is what a session works on. The texts are elsewhere, sealed; here are their names.
type Input struct {
	Text        wire.ID  `json:"text"`
	Voice       Voice    `json:"voice"`
	Attachments []string `json:"attachments,omitzero"`
	// Memory is what K12 knows about the task.
	Memory wire.ID `json:"memory,omitzero"`
}

// Basis is what a session was started with. It never changes.
type Basis struct {
	ID    wire.ID       `json:"id"`
	Run   wire.ID       `json:"run"`
	Trace callctx.Trace `json:"trace"`
	Mode  Mode          `json:"mode"`
	// Area is empty for a test: K08 names none.
	Area wire.Area `json:"area,omitzero"`
	// Purpose is what the agent works for (K03).
	Purpose string  `json:"purpose"`
	Starter Starter `json:"starter"`
	Input   Input   `json:"input"`
	// Agent runs in the version whose manifest has the hash.
	Agent      wire.Pseudonym `json:"agent,omitzero"`
	Version    string         `json:"version,omitzero"`
	Manifest   wire.Hash      `json:"manifest,omitzero"`
	Deployment wire.ID        `json:"deployment,omitzero"`
	// Definition is the hash of what the brief says about the agent: its manifest and its tools.
	Definition wire.Hash `json:"definition,omitzero"`
	// Principal has delegated: the person, or a service account. Person may see what is said in the
	// session: the same one, or whoever instructs the agent of the account.
	Principal  wire.Pseudonym `json:"principal,omitzero"`
	Person     wire.Pseudonym `json:"person,omitzero"`
	Delegation wire.ID        `json:"delegation,omitzero"`
	// Once says that the delegation is good for a single task grant.
	Once    bool    `json:"once,omitzero"`
	Mandate Mandate `json:"mandate,omitzero"`
	Trigger wire.ID `json:"trigger,omitzero"`
	// Front says that somebody from outside talks to the agent and waits for it, for example in a
	// call.
	Front bool `json:"front,omitzero"`
	// Case is there for a test only.
	Case *Case `json:"case,omitzero"`
	// Scopes are those of the task. Classes and Profile are the data classes and the marks that
	// both the definition of the agent and its admission allow.
	Scopes  []string     `json:"scopes"`
	Classes []string     `json:"classes"`
	Profile []marks.Mark `json:"profile"`
	Limits  Limits       `json:"limits"`
}

// Limits are the most that a session may use (K06 LLD 2.1).
type Limits struct {
	Steps int  `json:"steps"`
	Cost  Cost `json:"cost"`
	// Work is the time for work. The time for which it waits for a person counts only in a front
	// session.
	Work wire.Duration `json:"work"`
	// Wait is the longest time for which it waits for somebody, and Silence the longest one without
	// a sign of the agent program.
	Wait    wire.Duration `json:"wait"`
	Silence wire.Duration `json:"silence"`
}

// Cost is an amount of money in millionths of a euro, as exact as K10 says it.
type Cost int64
