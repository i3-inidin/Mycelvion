// Package facts keeps what K02 knows about people and services for the few seconds in which K03 may
// use it again (K03 LLD 8). Without current facts there is no decision: K03 halts.
package facts

import (
	"context"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// MaxAge is how long facts are used, counted from the question to K02.
	MaxAge = 10 * time.Second
	// maxEntries bounds the memory; with more people in ten seconds K03 asks K02 more often.
	maxEntries = 50_000
	// maxQuestions is how many questions to K02 run at a time.
	maxQuestions = 32
)

// Principal is what K02 knows about a person or a service.
type Principal struct {
	ID     wire.Pseudonym
	State  string
	Areas  []string
	Groups []string
	// Manager is empty when the IDM names none.
	Manager wire.Pseudonym
	// RevokedBefore is zero when nothing was revoked.
	RevokedBefore time.Time
}

// Source asks K02 about a principal. It returns nil when K02 does not know it.
type Source func(ctx context.Context, id wire.Pseudonym) (*Principal, error)

// Answer holds the facts for one question to K03.
type Answer struct {
	// Principals has nobody whom K02 does not know.
	Principals map[wire.Pseudonym]*Principal
	// Asked is when the oldest of the facts were asked for, also of those K02 does not know.
	Asked time.Time
}

// Cache is a Source with a memory. Questions about the same principal at the same time are asked once.
type Cache struct {
	source Source
	slots  chan struct{}

	mu      sync.Mutex
	entries map[wire.Pseudonym]*entry
	swept   time.Time
}

// entry is a question to K02, answered or under way. After done is closed, nobody changes it.
type entry struct {
	asked     time.Time
	done      chan struct{}
	principal *Principal
	err       error
}

// NewCache returns an empty cache above a source.
func NewCache(source Source) *Cache {
	return &Cache{source: source, slots: make(chan struct{}, maxQuestions), entries: map[wire.Pseudonym]*entry{}}
}

// About returns the facts about several principals. When K02 cannot answer about one of them, that is
// an error; a part of the facts would lead to a wrong decision.
func (c *Cache) About(ctx context.Context, ids ...wire.Pseudonym) (Answer, error) {
	asked := make(map[wire.Pseudonym]*entry, len(ids))
	for _, id := range ids {
		asked[id] = c.entry(ctx, id)
	}
	answer := Answer{Principals: map[wire.Pseudonym]*Principal{}}
	for id, found := range asked {
		select {
		case <-found.done:
		case <-ctx.Done():
			return Answer{}, ctx.Err()
		}
		if found.err != nil {
			return Answer{}, found.err
		}
		if found.principal != nil {
			answer.Principals[id] = found.principal
		}
		if answer.Asked.IsZero() || found.asked.Before(answer.Asked) {
			answer.Asked = found.asked
		}
	}
	return answer, nil
}

// Forget drops the facts about a principal, because K02 has said that something changed. A question
// that is under way may still get the old facts; the next one does not.
func (c *Cache) Forget(id wire.Pseudonym) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, id)
}

// ForgetAll drops all facts.
func (c *Cache) ForgetAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
}

// Age returns the age of the oldest facts that may still be used, or zero without any.
func (c *Cache) Age() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	var oldest time.Duration
	for _, each := range c.entries {
		if age := time.Since(each.asked); age < MaxAge {
			oldest = max(oldest, age)
		}
	}
	return oldest
}

// entry returns the current entry about a principal and asks K02 if there is none.
func (c *Cache) entry(ctx context.Context, id wire.Pseudonym) *entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if found, known := c.entries[id]; known && time.Since(found.asked) < MaxAge {
		return found
	}
	c.makeRoom()
	asked := &entry{asked: time.Now(), done: make(chan struct{})}
	c.entries[id] = asked
	// Others may wait for the same answer, so it does not end with the call that asked first.
	go c.ask(context.WithoutCancel(ctx), id, asked)
	return asked
}

// ask asks K02 and wakes everybody who waits. A failure is not kept: the next question asks again.
func (c *Cache) ask(ctx context.Context, id wire.Pseudonym, asked *entry) {
	c.slots <- struct{}{}
	defer func() { <-c.slots }()
	asked.principal, asked.err = c.source(ctx, id)
	if asked.err != nil {
		c.mu.Lock()
		if c.entries[id] == asked {
			delete(c.entries, id)
		}
		c.mu.Unlock()
	}
	close(asked.done)
}

// makeRoom removes facts that are too old, every few seconds, and any facts when there are too many.
func (c *Cache) makeRoom() {
	full := len(c.entries) >= maxEntries
	if !full && time.Since(c.swept) < MaxAge {
		return
	}
	c.swept = time.Now()
	for id, each := range c.entries {
		if time.Since(each.asked) >= MaxAge {
			delete(c.entries, id)
		}
	}
	// A tenth goes at once, so that a full cache is not searched for every new principal.
	for id := range c.entries {
		if len(c.entries) < maxEntries/10*9 {
			break
		}
		delete(c.entries, id)
	}
}
