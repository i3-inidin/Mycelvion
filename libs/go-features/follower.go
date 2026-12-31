// The way of the state from K18 into a unit: how often it is asked for, how long it counts, and what an
// event changes.

package features

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// pause is the time between two questions, shortPause the time after one without an answer.
	pause      = 20 * time.Second
	shortPause = 2 * time.Second
)

// answer is what K18 says about the features of a component.
type answer struct {
	Version int64 `json:"state_version"`
	// MaxAge is the number of seconds for which the answer counts.
	MaxAge int        `json:"max_age_seconds"`
	States []answered `json:"states"`
}

// answered is the state of one feature in one area.
type answered struct {
	Feature string    `json:"feature"`
	Area    wire.Area `json:"area"`
	State   string    `json:"state"`
}

// change is what the event k18.feature says.
type change struct {
	Feature string      `json:"feature"`
	Areas   []wire.Area `json:"areas"`
	Change  string      `json:"change"`
	Version int64       `json:"state_version"`
}

// Follower has the current state of the features that a component enforces.
type Follower struct {
	component string
	enforced  []string
	ask       func(ctx context.Context) (answer, error)
	errors    *problem.Catalogue
	log       *slog.Logger
	// wake ends the pause before the next question.
	wake chan struct{}

	mu    sync.RWMutex
	state State
	// version belongs to the answer behind the state; least is the lowest that the next one may have.
	version, least int64
	// until is when the state gets too old; expiry tells it to those who wait for a change.
	until  time.Time
	expiry *time.Timer
	// changed closes when the state changes.
	changed chan struct{}
	failure error
}

// newFollower returns a follower without a state for a component, given by its number. One that
// enforces no feature has no reason to ask.
func newFollower(
	component string, ask func(ctx context.Context) (answer, error),
	failures *problem.Catalogue, log *slog.Logger,
) (*Follower, error) {
	shipped, err := Shipped()
	if err != nil {
		return nil, err
	}
	var enforced []string
	for feature, components := range shipped {
		if slices.Contains(components, component) {
			enforced = append(enforced, feature)
		}
	}
	if len(enforced) == 0 {
		return nil, fmt.Errorf("the feature catalogue names no feature that %s enforces", component)
	}
	return &Follower{
		component: component, enforced: enforced, ask: ask, errors: failures, log: log,
		wake: make(chan struct{}, 1), changed: make(chan struct{}),
	}, nil
}

// State returns what is on now, and a channel that closes when this is no longer so: a feature was
// switched, or the state has become unknown.
func (f *Follower) State() (State, <-chan struct{}) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if !f.current() {
		return State{}, f.changed
	}
	return f.state, f.changed
}

// fault returns why the state is unknown, or nil.
func (f *Follower) fault() error {
	f.mu.RLock()
	defer f.mu.RUnlock()
	switch {
	case f.current():
		return nil
	case f.failure == nil:
		return errors.New("no answer from k18 yet, so all features count as off")
	default:
		return fmt.Errorf("their state is unknown, so all features count as off: %w", f.failure)
	}
}

// current reports whether the state is young enough to count. Whoever asks has the lock.
func (f *Follower) current() bool {
	return time.Now().Before(f.until)
}

// run asks for the state until the context ends. After an answer it waits longer than after none, and
// an event ends the wait.
func (f *Follower) run(ctx context.Context) error {
	defer f.stopExpiry()
	failing := false
	for ctx.Err() == nil {
		err := f.poll(ctx)
		if err != nil && !failing && ctx.Err() == nil {
			f.log.Warn("state of the features not received", "error", err)
		}
		failing = err != nil
		wait := pause
		if failing {
			wait = shortPause
		}
		select {
		case <-ctx.Done():
		case <-f.wake:
		case <-time.After(wait):
		}
	}
	return nil
}

// poll asks once. The state counts from the moment of the question, because the answer may lack what
// changed after it was made.
func (f *Follower) poll(ctx context.Context) error {
	asked := time.Now()
	received, err := f.ask(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		err = f.accept(asked, received)
	}
	f.failure = err
	return err
}

// accept takes over an answer. One that is older than what K18 has said before may have something on
// that is off by now, so it is no answer.
func (f *Follower) accept(asked time.Time, received answer) error {
	if received.Version < f.least {
		return fmt.Errorf("k18 answers with state version %d after %d", received.Version, f.least)
	}
	on := map[place]bool{}
	for _, each := range received.States {
		if each.State == "on" && slices.Contains(f.enforced, each.Feature) {
			on[place{each.Feature, each.Area}] = true
		}
	}
	news := !f.current()
	f.version, f.least = received.Version, received.Version
	f.until = asked.Add(time.Duration(received.MaxAge) * time.Second)
	if f.expiry != nil {
		f.expiry.Stop()
	}
	f.expiry = time.AfterFunc(time.Until(f.until), f.expire)
	if f.replace(State{on}) || news {
		f.log.Info("state of the features", "version", f.version, "on", len(on))
	}
	return nil
}

// expire tells that the state has become unknown.
func (f *Follower) expire() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.current() {
		return
	}
	f.log.Warn("the state of the features is unknown, all count as off", "error", f.failure)
	f.replace(State{})
}

// stopExpiry ends the watch over the age of the state.
func (f *Follower) stopExpiry() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.expiry != nil {
		f.expiry.Stop()
	}
}

// replace sets the state and reports whether it is another one.
func (f *Follower) replace(state State) bool {
	if maps.Equal(state.on, f.state.on) {
		return false
	}
	f.state = state
	close(f.changed)
	f.changed = make(chan struct{})
	return true
}

// receive takes an event of K18. What is switched off is off at once. What is switched on waits for
// the answer of K18, so that an event alone never opens anything.
func (f *Follower) receive(event events.Event) {
	if event.Type != "k18.feature" {
		return
	}
	var told change
	if err := event.Decode(&told); err != nil {
		f.log.Error("event about a feature not understood", "id", string(event.ID), "error", err)
		return
	}
	if !slices.Contains(f.enforced, told.Feature) {
		return
	}
	if f.apply(told) {
		select {
		case f.wake <- struct{}{}:
		default:
		}
	}
}

// apply takes over what an event switches off and reports whether the state lacks the change.
func (f *Follower) apply(told change) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if told.Version <= f.version {
		return false
	}
	f.least = max(f.least, told.Version)
	if told.Change == "deactivated" && f.replace(f.state.without(told.Feature, told.Areas)) {
		f.log.Info("feature switched off", "version", told.Version, "feature", told.Feature, "areas", told.Areas)
	}
	return true
}
