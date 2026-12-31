// Calls of the agent program that go on to another component. There is never more than one in a
// session.

package session

import "time"

// Call is the one that is under way. When its time is over and nobody has said how it went, nobody
// will.
type Call struct {
	// Task is the step of the plan that it belongs to, 0 for a plan or a token.
	Task  int       `json:"task,omitzero"`
	Began time.Time `json:"began"`
	Until time.Time `json:"until"`
}

// Hold begins a call that is no step: a plan or a token at K02.
func (s *Session) Hold(now, until time.Time) error {
	if err := s.free(now); err != nil {
		return err
	}
	s.Call, s.Seen = &Call{Began: now, Until: until}, now
	return nil
}

// Release says that the call under way is over. After ErrEnded the agent program must not get what
// came of it, because the session has ended meanwhile, or does so now.
func (s *Session) Release(now time.Time) error {
	if s.State == Ended {
		return ErrEnded
	}
	s.Call, s.Seen = nil, now
	if s.Leaving != "" {
		s.End(s.Leaving, now)
		return ErrEnded
	}
	return nil
}
