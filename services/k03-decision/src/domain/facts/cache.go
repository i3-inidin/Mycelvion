// Package facts keeps what other components know for the short time in which K03 may use it again: facts
// of K02 about people and services, and what K04 has admitted (K03 LLD 8 and 9). Without a current
// answer there is no decision: K03 halts.
package facts

import (
	"context"
	"maps"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// MaxAge is how long facts are used, counted from the question to K02.
const MaxAge = 10 * time.Second

// Principal is what K02 knows about a person or a service.
type Principal struct {
	ID     wire.Pseudonym
	State  string
	Areas  []string
	Groups []string
	// Roles hold in one area each. Those that hold in every area of a person are among the groups too.
	Roles []Role
	// Manager is empty when the IDM names none.
	Manager wire.Pseudonym
	// RevokedBefore is zero when nothing was revoked.
	RevokedBefore time.Time
	// Account says more about a service account.
	Account Account
}

// Account is what K02 knows about the service account of an organisational agent (ADR-0025).
type Account struct {
	Owner  wire.Pseudonym `json:"owner"`
	Deputy wire.Pseudonym `json:"deputy"`
	// Users is the group of those who may use and instruct the agent.
	Users string `json:"users"`
	// External says that the agent talks to people outside (ADR-0027).
	External bool `json:"external"`
}

// Role is a role of the platform, such as policy-admins, and an area in which a person has it.
type Role struct {
	Name string    `json:"role"`
	Area wire.Area `json:"area"`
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

// Cache is a Source with a memory.
type Cache struct {
	memory *memory[wire.Pseudonym, *Principal]
}

// NewCache returns an empty cache above a source.
func NewCache(source Source) *Cache {
	ask := func(ctx context.Context, id wire.Pseudonym) (*Principal, time.Duration, error) {
		found, err := source(ctx, id)
		return found, MaxAge, err
	}
	return &Cache{newMemory(MaxAge, ask)}
}

// About returns the facts about several principals. When K02 cannot answer about one of them, that is
// an error.
func (c *Cache) About(ctx context.Context, ids ...wire.Pseudonym) (Answer, error) {
	found, asked, err := c.memory.about(ctx, ids)
	if err != nil {
		return Answer{}, err
	}
	maps.DeleteFunc(found, func(_ wire.Pseudonym, known *Principal) bool { return known == nil })
	return Answer{Principals: found, Asked: asked}, nil
}

// Forget drops the facts about a principal, because K02 has said that something changed.
func (c *Cache) Forget(id wire.Pseudonym) {
	c.memory.forget(id)
}

// ForgetAll drops all facts.
func (c *Cache) ForgetAll() {
	c.memory.forgetAll()
}

// Age returns the age of the oldest facts that may still be used, or zero without any.
func (c *Cache) Age() time.Duration {
	return c.memory.age()
}
