// What a unit knows about its database: until when it has every erasure, and whether K17 was asked about it.

package privacy

import (
	"errors"
	"sync"
	"time"
)

// errNotCompared is the state of a unit that has just started, or whose database was put back.
var errNotCompared = errors.New("the database is not yet compared with the erasures at K17")

// mark is the time until which the database has every erasure that K17 has named to the component.
type mark struct {
	until time.Time
	// plausible says that this time has come already.
	plausible bool
}

// since returns the time from which something can be missing; zero means that nobody knows.
func (m mark) since() time.Time {
	if !m.plausible || m.until.Unix() <= 0 {
		return time.Time{}
	}
	return m.until
}

// comparison is what this instance knows. Only compare uses the first three fields.
type comparison struct {
	// last is the time that this instance has seen last. One before it means that the database was put back.
	last time.Time
	// asked is the time of the database when K17 has answered last.
	asked time.Time
	// failures counts how often K17 could not be asked since the last answer.
	failures int

	mu sync.Mutex
	// compared says that K17 was asked since the start, or since the database was put back.
	compared bool
	// state says what is missing or not known; nil means nothing.
	state error
}

// missing returns why an erased person can still be in the database, or nil.
func (c *comparison) missing() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// answered says whether the database is compared with K17.
func (c *comparison) answered() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.compared
}

// note keeps the state.
func (c *comparison) note(state error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state = state
}

// restart begins again, because the database is another one than before.
func (c *comparison) restart() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.compared, c.state = false, errNotCompared
}

// due says whether K17 has to be asked now: at the start, after the database was put back, and regularly.
func (c *comparison) due(found mark) bool {
	return !c.answered() || found.until.Sub(c.asked) >= often
}

// reached notes that the database is complete until a time, and whether K17 was asked for that. It returns true if
// the database was not compared before.
func (c *comparison) reached(until time.Time, asked bool) bool {
	c.last = until
	if asked {
		c.asked, c.failures = until, 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	first := !c.compared
	c.compared = true
	return first
}

// pause returns the time until the next look.
func (c *comparison) pause(state error) time.Duration {
	if state == nil {
		return watch
	}
	return min(soon<<min(max(c.failures-1, 0), 8), most)
}
