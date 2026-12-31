// An answer as a stream of events.

package api

import (
	"context"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/asking"
)

// signOfLife is the pause between two comments that show a caller that its answer is still in work.
const signOfLife = 5 * time.Second

// speaker tells the caller what happens. Steps, claims and signs of life come from different places, and the
// stream takes one of them at a time.
type speaker struct {
	mu     sync.Mutex
	events *server.Events
}

// progress is Progress in the contract.
type progress struct {
	Step asking.Step `json:"step"`
}

// Step implements asking.Listener.
func (s *speaker) Step(step asking.Step) error { return s.send("status", progress{step}) }

// Claim implements asking.Listener.
func (s *speaker) Claim(claim answers.Claim) error { return s.send("claim", claim) }

// send sends an event.
func (s *speaker) send(name string, message any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.events.Send(name, message)
}

// breathe sends signs of life until the context ends or the caller does not take them any more.
func (s *speaker) breathe(ctx context.Context) {
	ticker := time.NewTicker(signOfLife)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			err := s.events.KeepAlive()
			s.mu.Unlock()
			if err != nil {
				return
			}
		}
	}
}

// stream makes the answer while the caller listens. Only the event done has the answer; what the caller gets
// before it is checked, but does not count without it.
func (j *job) stream(events *server.Events) error {
	to := &speaker{events: events}
	ctx, end := context.WithCancel(events.Context())
	var breathing sync.WaitGroup
	breathing.Go(func() { to.breathe(ctx) })
	defer breathing.Wait()
	defer end()
	answer, err := j.answer(events.Context(), to)
	if err != nil {
		return err
	}
	return to.send("done", answer)
}
