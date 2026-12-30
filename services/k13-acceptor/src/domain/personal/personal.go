// Package personal makes what entries say about people unreadable without a key of that person (K13
// LLD 2.3). Every person in an entry has a part of their own, sealed under a data key that only their
// ring for the year and the retention class opens. K18 keeps the rings: when it destroys one, all parts
// under it are gone, while the entries and their proofs stay.
package personal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
)

// purpose is the purpose of the rings in the key catalogue (K18 LLD 3).
const purpose = "k13.person"

// ErrOutdated is wrapped when prepared parts do not fit the place that an entry gets: a new year has
// begun, or their keys were held for too long. New keys will do.
var ErrOutdated = errors.New("the keys of the personal parts are outdated")

// Keys gives out data keys; it is K18.
type Keys interface {
	// New returns a data key under a ring, which it creates when it is needed for the first time. The
	// area is that of the entry. The binding must be the same when the key is opened.
	New(ctx context.Context, ring keys.Ring, area wire.Area, binding string) (Key, error)
	// Open returns the data key of a stored part.
	Open(ctx context.Context, part entry.PersonalPart, binding string) (Cipher, error)
}

// Cipher seals and opens data. What was sealed for one place does not open for another.
type Cipher interface {
	Seal(data []byte, place string) ([]byte, error)
	Open(sealed []byte, place string) ([]byte, error)
}

// Key is a new data key with the form in which it is stored.
type Key struct {
	Cipher

	// Wrapper is the key of the ring that wraps the data key.
	Wrapper wire.KeyRef
	Wrapped []byte
}

// Parts are the personal parts of one draft. They have their keys and lack only their place.
type Parts struct {
	year  int
	parts []part
}

// part is what an entry says about one person.
type part struct {
	ring   string
	key    Key
	fields []byte
}

// Prepare gets a data key for every person in a draft.
func Prepare(ctx context.Context, from Keys, draft intake.Draft) (Parts, error) {
	made := Parts{year: time.Now().UTC().Year()}
	for _, person := range draft.Persons {
		ring := keys.Ring{
			Purpose: purpose, Holder: wire.Pseudonym(person.Pseudonym), Year: made.year, Retention: draft.Retention,
		}
		key, err := from.New(ctx, ring, draft.Entry.Area, draft.Entry.Type)
		if err != nil {
			return Parts{}, err
		}
		made.parts = append(made.parts, part{ring.ID(), key, person.Fields})
	}
	return made, nil
}

// SealInto adds the parts to an entry that has its time and its predecessor. The error wraps
// ErrOutdated when the parts need new keys.
func (p Parts) SealInto(target *entry.Entry) error {
	if len(p.parts) == 0 {
		return nil
	}
	if target.Time.Year() != p.year {
		return fmt.Errorf("%w: they are for %d", ErrOutdated, p.year)
	}
	where, err := placeOf(*target)
	if err != nil {
		return err
	}
	sealed := make([]entry.PersonalPart, len(p.parts))
	for index, each := range p.parts {
		ciphertext, err := each.key.Seal(each.fields, where)
		if errors.Is(err, keys.ErrExpired) {
			return fmt.Errorf("%w: %w", ErrOutdated, err)
		}
		if err != nil {
			return fmt.Errorf("personal part %d: %w", index+1, err)
		}
		sealed[index] = entry.PersonalPart{
			Ring: each.ring, Key: each.key.Wrapper, Ciphertext: ciphertext, WrappedKey: each.key.Wrapped,
		}
	}
	target.PersonalParts = sealed
	return nil
}

// Same reports whether a stored entry says the same about people as a draft that matches it.
func Same(ctx context.Context, from Keys, draft intake.Draft, stored entry.Entry) (bool, error) {
	where, err := placeOf(stored)
	if err != nil {
		return false, err
	}
	for index, each := range stored.PersonalParts {
		key, err := from.Open(ctx, each, stored.Type)
		if err != nil {
			return false, err
		}
		fields, err := key.Open(each.Ciphertext, where)
		if err != nil {
			return false, fmt.Errorf("personal part %d: %w", index+1, err)
		}
		if !bytes.Equal(fields, draft.Persons[index].Fields) {
			return false, nil
		}
	}
	return true, nil
}

// placeOf returns the additional data of the personal parts of an entry: its type and its predecessor.
// The leaf of the predecessor names one place in one epoch, so a part opens nowhere else.
func placeOf(stored entry.Entry) (string, error) {
	text, err := wire.Canonical(struct {
		Previous wire.Hash `json:"previous"`
		Type     string    `json:"type"`
	}{stored.Previous, stored.Type})
	return string(text), err
}
