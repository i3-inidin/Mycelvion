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
type Fact struct {
	Change Change
	// Refused is the mark that the session must not have, when something was held back. Action is
	// what would have brought it, and Tool what would have done that, if it is known.
	Refused marks.Mark
	Action  string
	Tool    string
}

// Change says what has happened to a session.
type Change string

// The changes that others hear of, as the evidence type k06.session calls them.
const (
	Began    Change = "started"
	Held     Change = "blocked"
	Answered Change = "answered"
	Over     Change = "ended"
)

// Step is a step as those see it who may see the session: without what it was about.
type Step struct {
	Number  int    `json:"number"`
	Kind    string `json:"kind"`
	Target  string `json:"target,omitzero"`
	Result  string `json:"result"`
	Attempt int    `json:"attempt"`
	// Reason is the code of the error, and By who has refused the step of a test.
	Reason string `json:"reason,omitzero"`
	By     string `json:"by,omitzero"`
	// Text names what the step of a test was about. No other session keeps that.
	Text wire.ID `json:"text,omitzero"`
	// Marks are those of the session after the step.
	Marks marks.Set `json:"marks"`
	Began time.Time `json:"began"`
	// Took is in milliseconds.
	Took int64 `json:"took"`
}

// Kinds and results of steps, as the contract calls them.
const (
	Message = "message"
	Memory  = "memory"

	OK        = "ok"
	Refusal   = "refused"
	Failure   = "failed"
	Undecided = "waiting"
)

// News is something that the agent program is told: words, a decision, or a ticket to open the
// session once more. Text and Ticket name what was sealed.
type News struct {
	Number      int      `json:"number"`
	Text        wire.ID  `json:"text,omitzero"`
	Voice       Voice    `json:"voice,omitzero"`
	Declaration wire.ID  `json:"declaration,omitzero"`
	Decision    Decision `json:"decision,omitzero"`
	Ticket      wire.ID  `json:"ticket,omitzero"`
}

// Decision is what people have decided about a declaration (K11 LLD 3.4).
type Decision struct {
	// State is confirmed, rejected or expired.
	State string `json:"state"`
	// Expires is the time until which a confirmation counts.
	Expires time.Time `json:"expires,omitzero"`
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
	if s.EndReason == Killed {
		return append([]Closing{s.sandbox()}, open...)
	}
	return append(open, s.sandbox())
}

// Claimed says that the sandbox of the session is there. When the session has ended meanwhile, whoever closed it
// may have found no sandbox yet, so the sandbox has to go once more.
func (s *Session) Claimed(now time.Time) {
	if s.State == Ended {
		s.writes.Closings = append(s.writes.Closings, s.sandbox())
		return
	}
	s.Seen = now
}

// sandbox returns that the sandbox has to go.
func (s *Session) sandbox() Closing {
	return Closing{Kind: SandboxOpen, Name: s.Room.Place}
}

// rights returns what K02 has to close.
func (s *Session) rights() []Closing {
	var rights []Closing
	if s.Plan != nil && s.Mode != Test {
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
