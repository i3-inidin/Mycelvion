// What belongs to a change of a session besides the session itself.

package session

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
)

// Writes is what belongs to a change of a session. All of it has to be written together with the
// session.
type Writes struct {
	Steps    []Step
	News     []News
	Facts    []Fact
	Closings []Closing
}

// Fact is something that others have to know about, from the events or the evidence chain.
type Fact string

// The facts, as the evidence type k06.session calls them.
const (
	Began Fact = "started"
	Over  Fact = "ended"
)

// Step is a step as those see it who may see the session: without what it was about.
type Step struct {
	Number  int
	Kind    string
	Target  string
	Result  string
	Attempt int
	// Reason is the code of the error.
	Reason string
	// Marks are those of the session after the step.
	Marks marks.Set
	Began time.Time
	Took  time.Duration
}

// Kinds and results of steps, as the contract calls them.
const (
	Message = "message"

	OK        = "ok"
	Refusal   = "refused"
	Failure   = "failed"
	Undecided = "waiting"
)

// News is something that the agent program is told: words, a decision, or a ticket to open the
// session once more. Text and Ticket name what was sealed.
type News struct {
	Number      int
	Text        wire.ID
	Voice       Voice
	Declaration wire.ID
	Decision    Decision
	Ticket      wire.ID
}

// Decision is what people have decided about a declaration (K11 LLD 3.4).
type Decision struct {
	// State is confirmed, rejected or expired.
	State string
	// Expires is the time until which a confirmation counts.
	Expires time.Time
}

// Closing is something elsewhere that is open when a session has ended.
type Closing struct {
	Kind ClosingKind
	// Name is that of the sandbox, otherwise an ID.
	Name string
	// Outcome is what the other side has to know about the end.
	Outcome string
}

// ClosingKind says what is open.
type ClosingKind string

// What can be open. K02 ends grants and plans with their runtime, but only after them it knows how
// the work has ended.
const (
	DeclarationOpen ClosingKind = "declaration"
	PlanOpen        ClosingKind = "plan"
	GrantOpen       ClosingKind = "grant"
	RuntimeOpen     ClosingKind = "runtime"
	SandboxOpen     ClosingKind = "sandbox"
)

// Take returns what belongs to the changes since the last time.
func (s *Session) Take() Writes {
	taken := s.writes
	s.writes = Writes{}
	return taken
}

// tell gives the agent program something new.
func (s *Session) tell(news News) {
	s.Told++
	news.Number = s.Told
	s.writes.News = append(s.writes.News, news)
}

// open returns what has to be closed after the end, in this order. A sandbox goes first when the
// session was killed, and last otherwise.
func (s *Session) open() []Closing {
	var open []Closing
	for _, declaration := range s.Pending {
		open = append(open, Closing{Kind: DeclarationOpen, Name: string(declaration)})
	}
	open = append(open, s.rights()...)
	sandbox := Closing{Kind: SandboxOpen, Name: s.Room.Place}
	if s.EndReason == Killed {
		return append([]Closing{sandbox}, open...)
	}
	return append(open, sandbox)
}

// rights returns what K02 has to close.
func (s *Session) rights() []Closing {
	var rights []Closing
	if s.Plan != nil {
		rights = append(rights, Closing{Kind: PlanOpen, Name: string(s.Plan.ID), Outcome: "closed"})
	}
	if s.Right.Grant != "" {
		rights = append(rights, Closing{Kind: GrantOpen, Name: string(s.Right.Grant)})
	}
	if s.Right.Runtime != "" {
		outcome := "stopped"
		if s.EndReason == Killed {
			outcome = "killed"
		}
		rights = append(rights, Closing{Kind: RuntimeOpen, Name: string(s.Right.Runtime), Outcome: outcome})
	}
	return rights
}
