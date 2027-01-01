// How a session is opened, waits and ends.

package session

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// enough is how long the right behind a session has to last, so that it is worth going on with it
// after a time of waiting.
const enough = 5 * time.Minute

// The codes of errors that a session finds by itself, without the component.
const (
	// noSandbox is that of a start, or of an agent program, of which nobody has heard any more.
	noSandbox = "unavailable.sandbox"
	// noAnswer is that of a call that has not come back.
	noAnswer = "unavailable.provider"
	// stolen is that of a ticket that somebody else has used too.
	stolen = "forbidden.session"
)

// own begins the codes of K06.
const own = "k06."

// Open binds the session to the key that its sandbox has made. The ticket counts once; the same key
// may repeat the call when the answer was lost. With ErrStolen the session ends.
func (s *Session) Open(ticket string, key Key, now time.Time) error {
	switch {
	case s.State == Ended:
		return ErrEnded
	case wire.SHA256([]byte(ticket)) != s.Room.Ticket:
		return ErrTicket
	case s.Room.Used && s.Room.Key != key:
		s.Fail(stolen, now)
		return ErrStolen
	}
	s.Room.Key, s.Room.Used, s.Seen = key, true, now
	return nil
}

// Allow notes what K02 has granted for the key.
func (s *Session) Allow(right Right, now time.Time) error {
	if s.State == Ended {
		return ErrEnded
	}
	s.Right, s.Seen = right, now
	return nil
}

// Work says that the agent program has its brief. The time for work begins; a repeat changes
// nothing.
func (s *Session) Work(now time.Time) error {
	switch {
	case s.State == Ended:
		return ErrEnded
	case s.State != Starting:
		return nil
	}
	s.State, s.Seen, s.Ends = Running, now, now.Add(time.Duration(s.Limits.Work))
	s.writes.Facts = append(s.writes.Facts, Fact{Change: Began})
	return nil
}

// Sign notes a sign of life of the agent program. When it rests although somebody has to decide
// about one of its actions, the session waits for that.
func (s *Session) Sign(rests bool, now time.Time) error {
	if s.State == Ended {
		return ErrEnded
	}
	s.Seen = now
	if rests && len(s.Pending) > 0 && s.Call == nil && s.State != Starting {
		s.wait(now)
	}
	return nil
}

// Ask lets the session wait for an answer to the question that is in the text.
func (s *Session) Ask(text wire.ID, now time.Time) error {
	if !s.HasCompany() {
		return ErrNobody
	}
	if err := s.free(now); err != nil {
		return err
	}
	s.Question, s.Seen = text, now
	s.wait(now)
	return nil
}

// Hear takes the words of the person, or of whoever talks to a front agent. The agent program gets
// them with its news, and a session that waits goes on.
func (s *Session) Hear(text wire.ID, now time.Time) error {
	switch {
	case !s.HasCompany():
		return ErrNobody
	case s.State == Ended || s.Leaving != "":
		return ErrEnded
	}
	voice := OfPerson
	if s.Front {
		voice = OfOutside
	}
	s.Steps++
	s.writes.Steps = append(s.writes.Steps, Step{
		Number: s.Steps, Kind: Message, Result: OK, Attempt: 1, Marks: s.Marks, Began: now,
	})
	s.tell(News{Text: text, Voice: voice})
	s.Question = ""
	s.resume(now)
	return nil
}

// Reopen begins to renew the right of a session whose person has come back. A runtime at K02 has
// one key and one life, so the agent program has to make a new key and to open the session with it
// once more. text names the new ticket; its old key stays good until then.
func (s *Session) Reopen(ticket wire.Hash, text wire.ID, now time.Time) error {
	if !s.NeedsRight(now) || !s.Room.Used {
		return ErrBusy
	}
	s.writes.Closings = append(s.writes.Closings, s.rights()...)
	s.Plan, s.Right, s.Room.Ticket, s.Room.Used = nil, Right{}, ticket, false
	s.tell(News{Ticket: text})
	return nil
}

// Decide takes what somebody has decided about a declaration at K11, and reports whether the
// session has waited for it. When its right is over meanwhile, the session goes on only after its
// person has come back.
func (s *Session) Decide(declaration wire.ID, decision Decision, now time.Time) bool {
	place := slices.Index(s.Pending, declaration)
	if place < 0 || s.State == Ended {
		return false
	}
	s.Pending = slices.Delete(slices.Clone(s.Pending), place, place+1)
	s.tell(News{Declaration: declaration, Decision: decision})
	if s.Question == "" && !s.NeedsRight(now) {
		s.resume(now)
	}
	return true
}

// Signal replaces what a front session wants K01 to know.
func (s *Session) Signal(signals Signals, now time.Time) error {
	switch {
	case !s.Front:
		return ErrNobody
	case s.State == Ended:
		return ErrEnded
	}
	s.Signals, s.Seen = signals, now
	return nil
}

// NeedsRight reports whether the session can go on only with a new right, because the one that it
// had is over after a time of waiting, or nearly so.
func (s *Session) NeedsRight(now time.Time) bool {
	return s.State == Waiting && s.canReturn() && now.Add(enough).After(s.Right.Ends)
}

// wait begins to wait, unless the session does so already.
func (s *Session) wait(now time.Time) {
	if s.State != Waiting {
		s.State, s.Since = Waiting, now
	}
}

// resume goes on after waiting. The time for which it has waited does not count, except when
// somebody from outside waits for the agent.
func (s *Session) resume(now time.Time) {
	if s.State != Waiting {
		return
	}
	if !s.Front {
		s.Ends = s.Ends.Add(now.Sub(s.Since))
	}
	s.State, s.Since = Running, time.Time{}
}

// free returns why the agent program can begin nothing new at the moment.
func (s *Session) free(now time.Time) error {
	switch {
	case s.State == Ended || s.Leaving != "":
		return ErrEnded
	case s.State == Starting || s.State == Waiting || s.Call != nil:
		return ErrBusy
	case !now.Before(s.Ends):
		return ErrUsedUp
	}
	return nil
}

// Due returns when the session ends by itself if nothing happens before, and why.
func (s *Session) Due() (time.Time, Reason) {
	if s.Call != nil {
		return s.Call.Until, Failed
	}
	due, reason := s.Seen.Add(time.Duration(s.Limits.Silence)), Failed
	for _, end := range s.ends() {
		if !end.IsZero() && end.Before(due) {
			due, reason = end, Timeout
		}
	}
	return due, reason
}

// ends returns the times after which the session cannot go on in its state.
func (s *Session) ends() []time.Time {
	switch {
	case s.State == Starting:
		return nil
	case s.State != Waiting:
		return []time.Time{s.Ends, s.Right.Ends}
	}
	ends := []time.Time{s.Since.Add(time.Duration(s.Limits.Wait))}
	if s.Front {
		ends = append(ends, s.Ends)
	}
	if !s.canReturn() {
		ends = append(ends, s.Right.Ends)
	}
	return ends
}

// EndIfDue ends a session whose time is over, and reports whether it was.
func (s *Session) EndIfDue(now time.Time) bool {
	due, reason := s.Due()
	switch {
	case s.State == Ended || now.Before(due):
		return false
	case reason != Failed:
		s.End(reason, now)
	case s.Call != nil:
		s.Fail(noAnswer, now)
	default:
		s.Fail(noSandbox, now)
	}
	return true
}

// Fail ends a session because of an error of K06, by its code without the component. If the session
// could not even start, whoever repeats the request for it gets the same answer.
func (s *Session) Fail(code string, now time.Time) {
	if s.State == Starting {
		s.Fault = code
	}
	s.Break(own+code, now)
}

// Break ends a session because of an error of any component, by its whole code.
func (s *Session) Break(code string, now time.Time) {
	if s.State == Ended {
		return
	}
	s.Error = code
	s.End(Failed, now)
}

// Leave ends the session after the call that is under way, or at once if there is none.
func (s *Session) Leave(reason Reason, now time.Time) {
	switch {
	case s.State == Ended:
	case s.Call == nil:
		s.End(reason, now)
	default:
		s.Leaving = reason
	}
}

// Finish ends the session with what the agent program hands in. The hash of an answer is in the
// evidence chain already (I-03).
func (s *Session) Finish(reason Reason, answer Answer, now time.Time) error {
	switch {
	case s.State == Ended || s.Leaving != "":
		return ErrEnded
	case s.State == Starting || s.Call != nil:
		return ErrBusy
	}
	s.Answer = answer
	s.End(reason, now)
	return nil
}

// End ends the session, whatever it does. What is still open elsewhere is written down to be
// closed.
func (s *Session) End(reason Reason, now time.Time) {
	if s.State == Ended {
		return
	}
	if s.Call != nil && s.Call.Task > 0 {
		s.record(&s.Plan.Tasks[s.Call.Task-1], Failure, "", now)
	}
	s.State, s.EndReason, s.Ended = Ended, reason, now
	s.Call, s.Leaving, s.Question, s.Since = nil, "", "", time.Time{}
	s.writes.Closings = append(s.writes.Closings, s.open()...)
	s.writes.Facts = append(s.writes.Facts, Fact{Change: Over})
}
