// Tests of the circuit breakers and of the measured times.

package health

import (
	"slices"
	"testing"
	"time"
)

// clinic are the providers of a test with its clock, and the states they told.
type clinic struct {
	*Providers
	t     *testing.T
	clock time.Time
	told  []State
}

func open(t *testing.T) *clinic {
	made := &clinic{Providers: NewProviders(), t: t, clock: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
	made.Now = func() time.Time { return made.clock }
	made.Changed = func(_ string, state State) { made.told = append(made.told, state) }
	return made
}

// call makes a call that ends at once, and fails the test if the provider was down.
func (c *clinic) call(outcome Outcome, busy time.Duration) {
	c.t.Helper()
	attempt, begun := c.Begin("example", "large")
	if !begun {
		c.t.Fatalf("the provider is down at %s", c.clock)
	}
	attempt.End(outcome, busy)
}

// expect compares the state and what was told so far.
func (c *clinic) expect(state State, told ...State) {
	c.t.Helper()
	if got := c.States()["example"]; got != state || !slices.Equal(c.told, told) {
		c.t.Errorf("state %s after %v, expected %s after %v", got, c.told, state, told)
	}
}

func TestFailuresInARowOpenTheBreaker(t *testing.T) {
	c := open(t)
	for _, outcome := range []Outcome{Fails, Fails, Works, Fails, Nothing, Fails} {
		c.call(outcome, 0)
	}
	c.expect(Closed)
	c.call(Fails, 0)
	c.expect(Open, Open)
	c.clock = c.clock.Add(pause - time.Second)
	if _, begun := c.Begin("example", "large"); begun || !c.Down("example") || c.Down("another") {
		t.Error("a call begins although the breaker is open")
	}
	c.clock = c.clock.Add(time.Second)
	c.expect(HalfOpen, Open)
	if c.Down("example") {
		t.Error("nobody may try")
	}
}

func TestOneCallTriesForAll(t *testing.T) {
	c := open(t)
	late, _ := c.Begin("example", "large")
	for range enough {
		c.call(Fails, 0)
	}
	c.clock = c.clock.Add(pause)
	trial, begun := c.Begin("example", "large")
	if _, second := c.Begin("example", "large"); !begun || second || !c.Down("example") {
		t.Error("not exactly one call tries")
	}
	late.End(Works, 0) // it began before all this and says nothing about now
	c.expect(HalfOpen, Open, HalfOpen)
	trial.End(Fails, 0)
	c.expect(Open, Open, HalfOpen, Open)

	c.clock = c.clock.Add(pause)
	c.call(Nothing, 0) // the caller left: the next one may try
	c.expect(HalfOpen, Open, HalfOpen, Open, HalfOpen)
	c.call(Works, 0)
	c.expect(Closed, Open, HalfOpen, Open, HalfOpen, Closed)
	c.call(Fails, 0)
	c.call(Fails, 0)
	c.expect(Closed, Open, HalfOpen, Open, HalfOpen, Closed)
}

func TestABusyProviderNamesTheTime(t *testing.T) {
	c := open(t)
	early, _ := c.Begin("example", "large")
	c.call(Fails, time.Minute)
	c.expect(Open, Open)
	early.End(Fails, time.Second) // a call that began before cannot make it shorter
	c.clock = c.clock.Add(time.Minute - time.Second)
	c.expect(Open, Open)
	c.clock = c.clock.Add(time.Second)
	c.call(Fails, 24*time.Hour)
	c.clock = c.clock.Add(longest)
	c.expect(HalfOpen, Open, HalfOpen, Open)
}

func TestLatencyIsThatOfTheLastHour(t *testing.T) {
	c := open(t)
	answer := func(took time.Duration) {
		attempt, _ := c.Begin("example", "large")
		c.clock = c.clock.Add(took)
		attempt.Answered()
		attempt.End(Works, 0)
	}
	if got := c.Latency("large"); got != 0 {
		t.Errorf("without a call: %s", got)
	}
	answer(time.Minute)
	c.clock = c.clock.Add(memory)
	for number := range 20 {
		answer(time.Duration(number+1) * time.Second)
	}
	if got := c.Latency("large"); got != 19*time.Second {
		t.Errorf("95 of 100 began within %s", got)
	}
	for range most + 10 {
		answer(time.Millisecond)
	}
	if got := len(c.times["large"]); got != most {
		t.Errorf("%d times are kept", got)
	}
}
