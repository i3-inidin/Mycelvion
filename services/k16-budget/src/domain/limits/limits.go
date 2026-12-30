// Package limits decides in which counters an action counts and whether it still fits there (K16 LLD
// 3.2).
package limits

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
)

// mostCounters bounds the counters of one action, e.g. of a mail to many recipients.
const mostCounters = 1000

// What can be wrong with an action.
var (
	// ErrIncomplete says that the action does not name what a limit counts by.
	ErrIncomplete = errors.New("a limit needs a key that the request does not have")
	// ErrTooMany says that the action counts in more counters than one check may touch.
	ErrTooMany = errors.New("the action has too many recipients and targets for one check")
)

// Unit says what a limit counts.
type Unit string

// The units of k16.budget.v1.
const (
	Count Unit = "count"
	Cents Unit = "amount_cents"
)

// Key names a part of an action. Every value of it has a counter of its own.
type Key string

// The keys of k16.budget.v1. The first two come from the token of the call.
const (
	Agent           Key = "agent"
	Principal       Key = "principal"
	Recipient       Key = "recipient"
	RecipientDomain Key = "recipient_domain"
	Target          Key = "target"
	Tool            Key = "tool"
)

// Limit is the most that may happen in a period.
type Limit struct {
	ID      wire.ID
	Area    wire.Area
	Name    string
	Unit    Unit
	Maximum int64
	Period  periods.Length
	Key     []Key
}

// Action is what an agent or a person wants to do.
type Action struct {
	// Quantities says how much of it counts in which limit.
	Quantities map[string]int64
	Principal  wire.Pseudonym
	// Agent is empty when no agent acts.
	Agent wire.Pseudonym
	// Values has the values of the keys that the token of the call does not have.
	Values map[Key][]string
}

// Share is what an action counts in one counter of a limit.
type Share struct {
	Limit    Limit
	Quantity int64
	// Member is the name of the counter: a hash of the values, so that nobody can read there to whom
	// somebody writes. It is empty when the whole area has one counter.
	Member string
	// Person is the person whom the counter is about, or empty.
	Person string
}

// Fits reports whether the share still fits beside what is used and reserved.
func (s Share) Fits(used, reserved int64) bool { return used+reserved+s.Quantity <= s.Limit.Maximum }

// Names returns the limits that the action names, in alphabetical order.
func (a Action) Names() []string { return slices.Sorted(maps.Keys(a.Quantities)) }

// Shares returns what the action counts in the limits of its area that it names. Every recipient of a
// mail counts with the whole quantity.
func (a Action) Shares(defined []Limit) ([]Share, error) {
	var shares []Share
	for _, limit := range defined {
		members, err := a.members(limit)
		if err != nil {
			return nil, err
		}
		if len(shares)+len(members) > mostCounters {
			return nil, ErrTooMany
		}
		share := Share{Limit: limit, Quantity: a.Quantities[limit.Name]}
		if slices.Contains(limit.Key, Principal) && a.Principal.IsPerson() {
			share.Person = string(a.Principal)
		}
		for _, member := range members {
			share.Member = member
			shares = append(shares, share)
		}
	}
	return shares, nil
}

// members returns the names of the counters of a limit in which the action counts, one for each
// combination of its values.
func (a Action) members(limit Limit) ([]string, error) {
	if len(limit.Key) == 0 {
		return []string{""}, nil
	}
	combinations := [][]string{{string(limit.ID)}}
	for _, key := range limit.Key {
		values := a.values(key)
		if len(values) == 0 {
			return nil, fmt.Errorf("%w: %s needs %s", ErrIncomplete, limit.Name, key)
		}
		if len(combinations)*len(values) > mostCounters {
			return nil, ErrTooMany
		}
		longer := make([][]string, 0, len(combinations)*len(values))
		for _, combination := range combinations {
			for _, value := range values {
				longer = append(longer, append(slices.Clone(combination), value))
			}
		}
		combinations = longer
	}
	members := make([]string, len(combinations))
	for index, combination := range combinations {
		text, err := json.Marshal(combination)
		if err != nil {
			return nil, fmt.Errorf("name of a counter: %w", err)
		}
		members[index] = string(wire.SHA256(text))
	}
	return members, nil
}

// values returns the different values of a key. Addresses and domains are the same in upper and lower
// case. An action without an agent counts as that of no agent.
func (a Action) values(key Key) []string {
	switch key {
	case Agent:
		return []string{string(a.Agent)}
	case Principal:
		return []string{string(a.Principal)}
	}
	values := slices.Clone(a.Values[key])
	if key == Recipient || key == RecipientDomain {
		for index := range values {
			values[index] = strings.ToLower(values[index])
		}
	}
	slices.Sort(values)
	return slices.Compact(values)
}

// Verdict says whether an action may take place.
type Verdict struct {
	// Full are the names of the limits in which it does not fit.
	Full []string
	// Undefined are the names of the limits that the area does not have. They deny too, because the
	// action would run without the limit that its type demands.
	Undefined []string
}

// Allows reports whether nothing denies the action.
func (v Verdict) Allows() bool { return len(v.Full)+len(v.Undefined) == 0 }

// Denying returns the names of all limits that deny, in alphabetical order.
func (v Verdict) Denying() []string {
	return slices.Sorted(slices.Values(slices.Concat(v.Full, v.Undefined)))
}
