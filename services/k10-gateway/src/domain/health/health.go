// Package health has what this instance has seen of the providers: a circuit breaker for each of them,
// and how long their models take to answer (K10 LLD 3.2 and 3.3). Another instance can have seen
// something else.
package health

import (
	"slices"
	"sync"
	"time"
)

// State is the state of a circuit breaker, with the names of the contract k10.events.v1.
type State string

// Closed lets every call through, Open none. HalfOpen lets one call try.
const (
	Closed   State = "closed"
	HalfOpen State = "half_open"
	Open     State = "open"
)

// Outcome is what a call has shown about its provider.
type Outcome int

const (
	// Nothing is the outcome of a call that ended for a reason of its caller or of K10.
	Nothing Outcome = iota
	// Works is that of a complete answer.
	Works
	// Fails is that of an answer that never came or broke off.
	Fails
)

const (
	// enough is the number of failures in a row that opens a breaker, and pause how long it stays open.
	enough = 3
	pause  = 30 * time.Second
	// longest is how long a provider can keep calls away by saying that it is busy.
	longest = 5 * time.Minute
	// memory is how long a measured time counts, and most how many of them K10 keeps per model.
	memory = time.Hour
	most   = 500
)

// Providers knows the providers that were called so far.
type Providers struct {
	// Now is the clock.
	Now func() time.Time
	// Changed, unless it is nil, hears of every new state in order. It must not wait or ask back.
	Changed func(provider string, state State)

	mu       sync.Mutex
	breakers map[string]*breaker
	times    map[string][]measured
}

// breaker is the circuit breaker of a provider.
type breaker struct {
	failures int
	// until is zero while the breaker is closed. Otherwise it is open until then and half-open after.
	until time.Time
	// trying says that the one call of a half-open breaker is under way.
	trying bool
	// told is the state that the others know.
	told State
}

// measured is how long a model took at some time.
type measured struct {
	at   time.Time
	took time.Duration
}

// NewProviders returns the state of an instance that has called nobody yet.
func NewProviders() *Providers {
	return &Providers{Now: time.Now, breakers: map[string]*breaker{}, times: map[string][]measured{}}
}

// Attempt is a call to a provider that is under way.
type Attempt struct {
	providers       *Providers
	provider, model string
	began           time.Time
	trial           bool
}

// Begin starts a call to a model, unless its provider is down. Whoever starts one has to end it.
func (p *Providers) Begin(provider, model string) (*Attempt, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	known, now := p.of(provider), p.Now()
	state := known.state(now)
	if state == Open || known.trying {
		return nil, false
	}
	if state == HalfOpen {
		known.trying = true
		p.tell(provider, known)
	}
	return &Attempt{p, provider, model, now, state == HalfOpen}, true
}

// Answered notes that the answer has begun.
func (a *Attempt) Answered() {
	p := a.providers
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.Now()
	times := append(p.times[a.model], measured{now, now.Sub(a.began)})
	p.times[a.model] = times[max(0, len(times)-most):]
}

// End says what the call has shown. A provider without a place can name the time after which it takes
// calls again; it is zero for every other failure.
func (a *Attempt) End(outcome Outcome, busy time.Duration) {
	p := a.providers
	p.mu.Lock()
	defer p.mu.Unlock()
	known := p.of(a.provider)
	if a.trial {
		known.trying = false
	}
	switch {
	case outcome == Works && (a.trial || known.until.IsZero()):
		known.failures, known.until = 0, time.Time{}
	case outcome == Fails:
		known.failures++
		if busy > 0 {
			known.open(p.Now().Add(min(busy, longest)))
		} else if a.trial || known.failures >= enough {
			known.open(p.Now().Add(pause))
		}
	}
	p.tell(a.provider, known)
}

// Down reports whether nobody may call a provider at the moment: its breaker is open, or half-open
// while another call tries.
func (p *Providers) Down(provider string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	known, called := p.breakers[provider]
	return called && (known.trying || known.state(p.Now()) == Open)
}

// States returns the state of every provider that was called.
func (p *Providers) States() map[string]State {
	p.mu.Lock()
	defer p.mu.Unlock()
	states := make(map[string]State, len(p.breakers))
	for provider, known := range p.breakers {
		states[provider] = known.state(p.Now())
	}
	return states
}

// Latency returns within which time 95 of 100 answers of a model began during the last hour, or zero if
// there were none.
func (p *Providers) Latency(model string) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	since := p.Now().Add(-memory)
	var recent []time.Duration
	for _, each := range p.times[model] {
		if each.at.After(since) {
			recent = append(recent, each.took)
		}
	}
	if len(recent) == 0 {
		return 0
	}
	slices.Sort(recent)
	return recent[(len(recent)*95+99)/100-1]
}

// of returns the breaker of a provider; the first call to one makes it.
func (p *Providers) of(provider string) *breaker {
	known, called := p.breakers[provider]
	if !called {
		known = &breaker{told: Closed}
		p.breakers[provider] = known
	}
	return known
}

// tell reports the state of a breaker if it is a new one.
func (p *Providers) tell(provider string, known *breaker) {
	state := known.state(p.Now())
	if state != known.told && p.Changed != nil {
		p.Changed(provider, state)
	}
	known.told = state
}

// open keeps calls away until a time. A call that began before the breaker opened can only make it
// longer.
func (b *breaker) open(until time.Time) {
	if until.After(b.until) {
		b.until = until
	}
}

// state returns the state at a time.
func (b *breaker) state(now time.Time) State {
	switch {
	case b.until.IsZero():
		return Closed
	case now.Before(b.until):
		return Open
	}
	return HalfOpen
}
