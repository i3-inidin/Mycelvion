// Package session is one run of an agent: what it was started with, its states, its plan with the
// steps, and its end (K06 LLD 2 and part 2). Its functions decide and change; the caller holds the
// lock on the session and writes it back, together with what else belongs to the change (Writes).
package session

import (
	"errors"
	"time"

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

// State is where a session is.
type State string

// The states. A blocked session goes on without the step that the rule of two did not let happen.
const (
	Starting State = "starting"
	Running  State = "running"
	Waiting  State = "waiting"
	Blocked  State = "blocked"
	Ended    State = "ended"
)

// Reason says why a session has ended.
type Reason string

// The reasons, as the contract explains them (EndReason).
const (
	Done       Reason = "done"
	Failed     Reason = "failed"
	Stopped    Reason = "stopped"
	Killed     Reason = "killed"
	Limit      Reason = "limit"
	Timeout    Reason = "timeout"
	Revoked    Reason = "revoked"
	FeatureOff Reason = "feature_off"
	Left       Reason = "left"
)

// Errors of a session that does not let something happen.
var (
	// ErrEnded says that the session takes nothing any more.
	ErrEnded = errors.New("the session has ended")
	// ErrBusy says that the session is in another call, or waits for somebody.
	ErrBusy = errors.New("the session is in another call, or waits")
	// ErrUsedUp says that nothing is left of a limit of the session.
	ErrUsedUp = errors.New("a limit of the session is used up")
	// ErrTicket says that somebody has a ticket that is not the one of the session.
	ErrTicket = errors.New("this is not the ticket of the session")
	// ErrStolen says that the ticket of the session comes again with another key, so one of the two
	// who have it is not the sandbox.
	ErrStolen = errors.New("another key has used the ticket of the session before")
	// ErrNobody says that nobody is there to whom the agent could talk.
	ErrNobody = errors.New("nobody is there in this session")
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
	Area  wire.Area     `json:"area"`
	// Purpose is what the agent works for (K03).
	Purpose string  `json:"purpose"`
	Starter Starter `json:"starter"`
	Input   Input   `json:"input"`
	// Agent runs in the version whose manifest has the hash.
	Agent      wire.Pseudonym `json:"agent,omitzero"`
	Version    string         `json:"version,omitzero"`
	Manifest   wire.Hash      `json:"manifest,omitzero"`
	Deployment wire.ID        `json:"deployment,omitzero"`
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

// Room is the sandbox of a session and the key that was made in it.
type Room struct {
	// Place is the name of the sandbox where it runs, and Isolation how it is apart from its host.
	Place     string `json:"place,omitzero"`
	Isolation string `json:"isolation,omitzero"`
	// Ticket is the hash of what opens the session. It is used up as soon as somebody has done so,
	// and Key is theirs.
	Ticket wire.Hash `json:"ticket,omitzero"`
	Used   bool      `json:"used,omitzero"`
	Key    Key       `json:"key,omitzero"`
}

// Key is the public key of a runtime: ML-DSA-65 in base64url, and the thumbprint that names it in
// proofs.
type Key struct {
	Public     string `json:"public"`
	Thumbprint string `json:"thumbprint"`
}

// Right is what K02 has granted for the key of a session. Without it the agent can do nothing.
type Right struct {
	Runtime wire.ID `json:"runtime,omitzero"`
	Grant   wire.ID `json:"grant,omitzero"`
	// Run is that of the mandate, in which every step runs.
	Run      wire.ID `json:"run,omitzero"`
	Autonomy string  `json:"autonomy,omitzero"`
	// Ends is the end of the runtime or of the grant, whatever comes first.
	Ends time.Time `json:"ends,omitzero"`
}

// Session is one run of an agent.
type Session struct {
	Basis

	State State `json:"state"`
	Room  Room  `json:"room"`
	Right Right `json:"right,omitzero"`
	// Marks only ever switch on. Class is the highest data class that was read, and Refused has the
	// marks that the session wanted and must not have, once that is in the evidence chain.
	Marks   marks.Set `json:"marks"`
	Class   string    `json:"class,omitzero"`
	Refused marks.Set `json:"refused,omitzero"`

	// Call is the one that is under way. There is never a second one.
	Call *Call `json:"call,omitzero"`
	// Steps counts the steps that have begun, and the words of people.
	Steps int  `json:"steps,omitzero"`
	Spent Cost `json:"spent,omitzero"`

	// Question names the text of an open question. Pending has the declarations about which
	// somebody has to decide. Told counts what the agent program was told.
	Question wire.ID   `json:"question,omitzero"`
	Pending  []wire.ID `json:"pending,omitzero"`
	Told     int       `json:"told,omitzero"`
	Signals  Signals   `json:"signals,omitzero"`
	Answer   Answer    `json:"answer,omitzero"`

	Started time.Time `json:"started"`
	// Ends is the end of the time for work; it moves while the session waits. Seen is the last sign
	// of the agent program, or the last progress of the start. Since is when the session began to
	// wait.
	Ends  time.Time `json:"ends"`
	Seen  time.Time `json:"seen"`
	Since time.Time `json:"since,omitzero"`
	// Leaving is why the session ends after the call that is under way.
	Leaving   Reason    `json:"leaving,omitzero"`
	Ended     time.Time `json:"ended,omitzero"`
	EndReason Reason    `json:"end_reason,omitzero"`

	writes Writes
}

// Answer names the text of an answer. Its hash is in the evidence chain before anybody can read it.
type Answer struct {
	Text wire.ID   `json:"text"`
	Hash wire.Hash `json:"hash"`
}

// Signals are for K01, from a front session (ADR-0029). They are no actions.
type Signals struct {
	Verification bool      `json:"verification_needed,omitzero"`
	Handover     *Handover `json:"handover,omitzero"`
}

// Handover asks K01 to let a person take over.
type Handover struct {
	Reason string `json:"reason"`
	Note   string `json:"note,omitzero"`
}

// New returns a session that starts now, with the marks that it has from the beginning. The error
// is a marks.Refusal when the agent must not have one of them, or marks.ErrProfile.
func New(basis Basis, first marks.Set, now time.Time) (*Session, error) {
	made := &Session{
		Basis: basis, State: Starting,
		Started: now, Ends: now.Add(time.Duration(basis.Limits.Work)), Seen: now,
	}
	allowed, err := made.allowed()
	if err != nil {
		return nil, err
	}
	if made.Marks, err = allowed.Add(marks.Set{}, first.List()...); err != nil {
		return nil, err
	}
	return made, nil
}

// allowed returns the marks that the session may have.
func (s *Session) allowed() (marks.Profile, error) {
	names := make([]string, len(s.Profile))
	for index, mark := range s.Profile {
		names[index] = string(mark)
	}
	return marks.NewProfile(names)
}

// HasCompany reports whether somebody is there to whom the agent can talk: the person who has
// asked, or in a front session whoever talks to it. A request of somebody else, a trigger and a
// workflow wait for nobody.
func (s *Session) HasCompany() bool {
	return s.Mode == Interactive && (s.Front || s.Mandate.Kind == UserRequest)
}

// canReturn reports whether the person can bring a new right when they come back after the end of
// the one before. Everybody else has no second mandate for the same work.
func (s *Session) canReturn() bool {
	return s.HasCompany() && !s.Front && !s.Once
}
