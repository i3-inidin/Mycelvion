// Package limit bounds what a person can ask of the platform in a minute (K01 LLD 5 and part 4, 1).
package limit

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Kind is what is counted.
type Kind string

const (
	// Calls are all requests with the rights of a person.
	Calls Kind = "calls"
	// Questions are those among them that the assistant answers.
	Questions Kind = "questions"
	// Halts are the requests with which people order halts and end them. They are not among the calls.
	Halts Kind = "halts"
)

// Who is a person with one of their clients. The web application is one of them.
type Who struct{ Person, Client wire.Pseudonym }

// Counter counts for all instances of the unit together.
type Counter interface {
	// Add counts one more. It returns how many there are in this minute, and how long the minute still
	// lasts.
	Add(ctx context.Context, who Who, kind Kind) (count int, left time.Duration, err error)
	// Forget drops what was counted in earlier minutes.
	Forget(ctx context.Context) error
}

// Service knows how much a person can have.
type Service struct {
	counter Counter
	most    map[Kind]int
}

// New returns the service with the most of each kind in a minute. Of a kind without a number, nobody
// gets anything.
func New(counter Counter, most map[Kind]int) *Service {
	return &Service{counter: counter, most: most}
}

// Take counts something for a person. When they have had enough in this minute, it returns how long they
// have to wait, otherwise 0.
func (s *Service) Take(ctx context.Context, who Who, kind Kind) (time.Duration, error) {
	count, left, err := s.counter.Add(ctx, who, kind)
	if err != nil || count <= s.most[kind] {
		return 0, err
	}
	return left, nil
}

// Forget drops what is not needed any more. Nobody shall see from it when somebody was at work.
func (s *Service) Forget(ctx context.Context) error {
	return s.counter.Forget(ctx)
}
