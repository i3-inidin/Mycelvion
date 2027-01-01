// Package session is one run of an agent: what it was started with, its states, its plan with the
// steps, and its end (K06 LLD 2 and part 2). Its functions decide and change; the caller holds the
// lock on the session and writes it back, together with what else belongs to the change (Writes).
package session

import (
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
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
	// Asked is there for tests only: the agent has asked somebody, and the case has no reply.
	Asked Reason = "asked"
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
	// errLeaves is the ErrEnded of a session that ends with this very change.
	errLeaves = fmt.Errorf("%w with this call", ErrEnded)
)

// Stays reports whether a change has to be written down although it has returned an error: the rule
// of two has refused something, the session has ended with the change, or somebody else has its
// ticket.
func Stays(err error) bool {
	var refusal *marks.Refusal
	return errors.As(err, &refusal) || errors.Is(err, errLeaves) || errors.Is(err, ErrStolen)
}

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
	// marks that the session wanted and must not have.
	Marks   marks.Set `json:"marks"`
	Class   string    `json:"class,omitzero"`
	Refused marks.Set `json:"refused,omitzero"`

	Plan *Plan `json:"plan,omitzero"`
	// Lost has what failed for good; nothing like it runs again in this session.
	Lost []Object `json:"lost,omitzero"`
	// Call is the one that is under way. There is never a second one.
	Call *Call `json:"call,omitzero"`
	// Planned counts the steps of all plans, Steps those that have begun and the words of people.
	Planned int  `json:"planned,omitzero"`
	Steps   int  `json:"steps,omitzero"`
	Spent   Cost `json:"spent,omitzero"`

	// Question names the text of an open question. Pending has the declarations about which
	// somebody has to decide. Told counts what the agent program was told.
	// Replies counts the replies of its case that the agent of a test has got.
	Question wire.ID   `json:"question,omitzero"`
	Pending  []wire.ID `json:"pending,omitzero"`
	Told     int       `json:"told,omitzero"`
	Replies  int       `json:"replies,omitzero"`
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
	// Fault is the code of the error that did not let the session start.
	Fault string `json:"fault,omitzero"`
	// Error is the code of the error with which a session has failed, with the component that had it.
	Error string `json:"error,omitzero"`

	// Revision counts the changes, for whoever waits for the next one. The store sets it.
	Revision int64 `json:"-"`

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
