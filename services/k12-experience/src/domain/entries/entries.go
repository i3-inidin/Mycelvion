// Package entries has the rules for what is remembered: what an entry says, for whom it is meant, and
// which one comes first (K12 LLD 2.2, 2.3 and 3.2).
package entries

import (
	"cmp"
	"errors"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Most is how many entries a personal store can hold, because all of them can go into one question.
const Most = 100

var (
	// ErrFull is returned when a personal store holds the most entries it can.
	ErrFull = errors.New("the personal store is full")
	// ErrUnknown is returned for an entry that the person does not have.
	ErrUnknown = errors.New("the person has no such entry")
	// ErrOther is returned when the key of a request was used for something else before.
	ErrOther = errors.New("the key of the request belongs to another instruction")
)

// Entry is something that is remembered, as the contract has it.
type Entry struct {
	ID      wire.ID        `json:"id"`
	Level   string         `json:"level"`
	Kind    string         `json:"kind"`
	Text    string         `json:"text"`
	Status  string         `json:"status"`
	Origin  string         `json:"origin"`
	Scope   Scope          `json:"scope,omitzero"`
	Created wire.Timestamp `json:"created"`
	Changed wire.Timestamp `json:"changed"`
}

// Scope says what an entry is about.
type Scope struct {
	CustomerRef string `json:"customer_ref,omitzero"`
}

// Instruction is what a person wants to be remembered.
type Instruction struct {
	Text        string `json:"text"`
	Level       string `json:"level"`
	CustomerRef string `json:"customer_ref,omitzero"`
}

// Entry returns the entry for an instruction. It needs no review, because the person has said it
// themself.
func (i Instruction) Entry(now wire.Timestamp) Entry {
	return Entry{
		ID: wire.NewID(), Level: i.Level, Kind: "preference", Text: i.Text,
		Status: "reviewed", Origin: "instruction", Scope: Scope{CustomerRef: i.CustomerRef},
		Created: now, Changed: now,
	}
}

// Newest puts what the person said last at the beginning.
func Newest(all []Entry) {
	slices.SortFunc(all, func(a, b Entry) int {
		return cmp.Or(b.Changed.Compare(a.Changed.Time), cmp.Compare(b.ID, a.ID))
	})
}

// Store is the personal store of a person as the database has it: sealed entries, and the data key
// that opens them once K18 has unwrapped it.
type Store struct {
	Key     wire.KeyRef
	Wrapped []byte
	Entries []Kept
}

// Kept is a sealed entry. The request is the key with which the caller marks repeats.
type Kept struct {
	ID      wire.ID
	Request string
	Sealed  []byte
}

// For returns the entry that a request has made.
func (s Store) For(request string) (Kept, bool) {
	place := slices.IndexFunc(s.Entries, func(kept Kept) bool { return kept.Request == request })
	if place < 0 {
		return Kept{}, false
	}
	return s.Entries[place], true
}
