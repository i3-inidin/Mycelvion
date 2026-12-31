// What a unit has in memory: which value counts, for how long, and when K18 is asked again.

package secrets

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

const (
	// pause keeps many calls from asking a K18 that has just not answered.
	pause = 2 * time.Second
	// again is the shortest time after which a value that a system outside refuses is read again.
	again = time.Minute
)

// ask reads a credential from K18 and says for how long its value may be kept.
type ask func(ctx context.Context, name string) (value string, lasts time.Duration, err error)

// Store has the credentials of one unit.
type Store struct {
	owner  string
	ask    ask
	errors *problem.Catalogue

	mu    sync.Mutex
	known map[string]*held
}

// held is what the unit knows about one credential.
type held struct {
	// turn has room for one: whoever reads the credential for all who need it now.
	turn chan struct{}
	// changes counts what K18 has reported, refused says that a system outside did not take the value. Both
	// may change at any time; everything below belongs to whoever has the turn.
	changes atomic.Int64
	refused atomic.Bool

	// seen is the number of changes that the value takes into account.
	seen    int64
	value   string
	read    time.Time
	until   time.Time
	failure error
}

// newStore returns a store that has nothing yet.
func newStore(owner string, question ask, failures *problem.Catalogue) *Store {
	return &Store{owner: owner, ask: question, errors: failures, known: map[string]*held{}}
}

// Value returns a credential by its reference, secret/<this unit>/<name>. Many calls that need the same one
// ask K18 once. The error unavailable.credential says that K18 has none, halted.keys that K18 does not
// answer; a value that was given up is never used instead.
func (s *Store) Value(ctx context.Context, ref string) (string, error) {
	kept, name, err := s.find(ref)
	if err != nil {
		return "", s.errors.New(missing, problem.WithCause(err))
	}
	select {
	case kept.turn <- struct{}{}:
	case <-ctx.Done():
		return "", context.Cause(ctx)
	}
	defer func() { <-kept.turn }()
	now, changes := time.Now(), kept.changes.Load()
	if kept.counts(now, changes) {
		return kept.value, kept.failure
	}
	value, lasts, err := s.ask(ctx, name)
	kept.refused.Store(false)
	kept.seen, kept.value, kept.read, kept.until, kept.failure = changes, value, now, now.Add(lasts), err
	return value, err
}

// counts reports whether the last answer of K18 is still the one to go by.
func (h *held) counts(now time.Time, changes int64) bool {
	age := now.Sub(h.read)
	switch {
	case h.seen != changes:
		return false
	case h.failure != nil:
		return age < pause
	default:
		return now.Before(h.until) && (!h.refused.Load() || age < again)
	}
}

// Refused tells that a system outside did not take the value, for example because somebody has replaced it
// there. The next call reads it again, unless it was read less than a minute ago.
func (s *Store) Refused(ref string) {
	if kept, _, err := s.find(ref); err == nil {
		kept.refused.Store(true)
	}
}

// receive takes an event of K18, which the bus has checked against the contract. Without the event transport
// a value is read again when its time is over or a system outside refuses it.
func (s *Store) receive(event events.Event) {
	var change struct {
		Owner string `json:"owner"`
		Name  string `json:"name"`
	}
	if err := event.Decode(&change); err != nil || change.Owner != s.owner {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if kept, used := s.known[change.Name]; used {
		kept.changes.Add(1)
	}
}

// find returns what is known about a credential, and its name. The references come from the configuration of
// the component, so there are only a few.
func (s *Store) find(ref string) (kept *held, name string, err error) {
	name, own := strings.CutPrefix(ref, "secret/"+s.owner+"/")
	if !own || name == "" {
		return nil, "", fmt.Errorf("%.120q names no credential of %s", ref, s.owner)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.known[name] == nil {
		s.known[name] = &held{turn: make(chan struct{}, 1)}
	}
	return s.known[name], name, nil
}
