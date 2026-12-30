// Tests of the follower over time: what counts as on, for how long, and when K18 is asked. They run in
// an artificial time, in which an hour takes a moment.

package features

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	agents = "front.agents"
	// voice is a feature that only K01 enforces.
	voice = "front.voice"

	sales, support = wire.Area("sales"), wire.Area("support")
)

// source plays K18 for a follower.
type source struct {
	mu      sync.Mutex
	next    answer
	failure error
	asked   []time.Time
}

// say sets the next answers: the state version and what is on.
func (s *source) say(version int64, on ...place) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next, s.failure = answer{Version: version, MaxAge: 60}, nil
	for _, each := range on {
		s.next.States = append(s.next.States, answered{each.feature, each.area, "on"})
	}
	s.next.States = append(s.next.States, answered{"people.availability-agents", sales, "off"})
}

// fail lets the next questions fail.
func (s *source) fail(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failure = errors.New(reason)
}

func (s *source) ask(context.Context) (answer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, time.Now())
	return s.next, s.failure
}

// questions returns when K18 was asked, as seconds since the first question.
func (s *source) questions() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	var seconds []int
	for _, each := range s.asked {
		seconds = append(seconds, int(each.Sub(s.asked[0])/time.Second))
	}
	return seconds
}

// follow runs a follower of K06 until the test ends.
func follow(t *testing.T, k18 *source) (*Follower, *servicetest.Log) {
	t.Helper()
	log := servicetest.NewLog()
	follower, err := newFollower("k06", k18.ask, problem.Shared("k06"), slog.New(log))
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = follower.run(t.Context()) }()
	synctest.Wait()
	return follower, log
}

// tell sends the follower an event of K18 and waits until it is handled.
func tell(t *testing.T, follower *Follower, told change) {
	t.Helper()
	event, err := events.New(Events, "spiffe://test/k18-features", wire.NewID(), "k18.feature", told)
	if err != nil {
		t.Fatal(err)
	}
	follower.receive(event)
	synctest.Wait()
}

// pass lets time go by, until everything that is due has happened.
func pass(period time.Duration) {
	time.Sleep(period)
	synctest.Wait()
}

// expect checks in which areas front agents are on.
func expect(t *testing.T, follower *Follower, areas ...wire.Area) {
	t.Helper()
	state, _ := follower.State()
	for _, area := range []wire.Area{sales, support} {
		if on := state.On(agents, area); on != slices.Contains(areas, area) {
			t.Errorf("front agents in %s: %t", area, on)
		}
	}
}

// closed reports whether a change was told.
func closed(changed <-chan struct{}) bool {
	select {
	case <-changed:
		return true
	default:
		return false
	}
}

func TestAnAnswerCountsForAMinuteFromTheQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k18 := &source{}
		k18.say(1, place{agents, sales})
		follower, log := follow(t, k18)
		_, changed := follower.State()
		k18.fail("nobody there")
		pass(time.Minute - time.Nanosecond)
		expect(t, follower, sales)
		if fault := follower.fault(); fault != nil || closed(changed) {
			t.Errorf("the state is given up too early: %v", fault)
		}
		pass(time.Nanosecond)
		expect(t, follower)
		fault := follower.fault()
		if fault == nil || !strings.Contains(fault.Error(), "nobody there") || !closed(changed) {
			t.Errorf("nobody learns that the state is unknown: %v", fault)
		}
		pass(time.Hour)
		k18.say(1, place{agents, sales})
		pass(shortPause)
		expect(t, follower, sales)
		if told := log.Messages(); !slices.Equal(told, []string{
			"state of the features", "state of the features not received",
			"the state of the features is unknown, all count as off", "state of the features",
		}) {
			t.Errorf("the log says %q", told)
		}
	})
}

func TestK18IsAskedMoreOftenWithoutAnAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k18 := &source{}
		k18.fail("not there yet")
		follower, _ := follow(t, k18)
		if fault := follower.fault(); fault == nil {
			t.Error("the state is known without an answer")
		}
		pass(3 * time.Second)
		k18.say(0)
		pass(50 * time.Second)
		if times := k18.questions(); !slices.Equal(times, []int{0, 2, 4, 24, 44}) {
			t.Errorf("k18 was asked after %v seconds", times)
		}
	})
}

func TestWhatIsSwitchedOffIsOffAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k18 := &source{}
		k18.say(4, place{agents, sales}, place{agents, support})
		follower, _ := follow(t, k18)
		_, changed := follower.State()
		pass(time.Second)
		tell(t, follower, change{agents, []wire.Area{sales}, "deactivated", 5})
		expect(t, follower, support)
		if times := k18.questions(); !closed(changed) || !slices.Equal(times, []int{0, 1}) {
			t.Errorf("nobody learns of the event; k18 was asked after %v seconds", times)
		}
		// K18 still answers with the state before the change.
		pass(10 * time.Second)
		expect(t, follower, support)
		k18.say(6, place{agents, sales})
		pass(shortPause)
		expect(t, follower, sales)
	})
}

func TestAnEventAloneSwitchesNothingOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k18 := &source{}
		k18.say(1)
		follower, _ := follow(t, k18)
		tell(t, follower, change{agents, []wire.Area{sales}, "activated", 2})
		expect(t, follower)
		k18.say(3, place{agents, sales}, place{agents, support})
		tell(t, follower, change{agents, []wire.Area{support}, "activated", 3})
		expect(t, follower, sales, support)
	})
}

func TestOtherEventsAndFeaturesChangeNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k18 := &source{}
		k18.say(5, place{agents, sales}, place{voice, sales}, place{"front.of-a-later-release", sales})
		follower, _ := follow(t, k18)
		state, changed := follower.State()
		if state.On(voice, sales) || state.On("front.of-a-later-release", sales) {
			t.Error("a feature is on that the component does not enforce")
		}
		tell(t, follower, change{agents, []wire.Area{sales}, "deactivated", 5})
		tell(t, follower, change{voice, []wire.Area{sales}, "deactivated", 6})
		follower.receive(events.Event{Type: "k18.update"})
		follower.receive(events.Event{Type: "k18.feature", Data: []byte(`{"feature":1}`)})
		synctest.Wait()
		expect(t, follower, sales)
		if times := k18.questions(); closed(changed) || len(times) != 1 {
			t.Errorf("k18 was asked after %v seconds", times)
		}
	})
}
