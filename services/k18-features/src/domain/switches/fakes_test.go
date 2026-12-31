// An evidence chain and a database in memory, for tests of the rules alone.

package switches_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

var errLost = errors.New("the confirmation got lost")

// chain keeps every entry. When it is silent, nobody learns that it has taken one.
type chain struct {
	entries []switches.Change
	silent  bool
	// epoch counts the losses, and first is how many entries are of the epochs before.
	epoch, first int
}

// lose begins a new epoch: numbers begin again, while a reader still finds what was there before.
func (c *chain) lose() {
	c.first = len(c.entries)
	c.epoch++
}

// add appends an entry.
func (c *chain) add(entry switches.Entry, at time.Time) switches.Change {
	place := wire.EvidenceRef{Sequence: uint64(len(c.entries[c.first:]))}
	place.Hash = wire.SHA256(fmt.Appendf(nil, "%d/%s", c.epoch, place.Form()))
	added := switches.Change{Entry: entry, Time: wire.At(at), Evidence: place}
	c.entries = append(c.entries, added)
	return added
}

// Write implements switches.Chain.
func (c *chain) Write(_ context.Context, entry switches.Entry) (wire.EvidenceRef, error) {
	added := c.add(entry, time.Now())
	if c.silent {
		return wire.EvidenceRef{}, errLost
	}
	return added.Evidence, nil
}

// Since implements switches.Chain.
func (c *chain) Since(_ context.Context, since time.Time, take func(found switches.Change) error) error {
	for _, entry := range c.entries {
		if entry.Time.Before(since) {
			continue
		}
		if err := take(entry); err != nil {
			return err
		}
	}
	return nil
}

// store is a database whose changes are kept together or not at all.
type store struct {
	position   switches.Position
	changes    []switches.Change
	challenges map[wire.ID]switches.Challenge
}

// Open implements switches.Books.
func (s *store) Open(_ context.Context, work func(book switches.Book) error) error {
	draft := &book{store{s.position, slices.Clone(s.changes), maps.Clone(s.challenges)}}
	if err := work(draft); err != nil {
		return err
	}
	*s = draft.store
	return nil
}

// states returns the newest state of every feature that somebody has switched, as feature@area.
func (s *store) states() map[string]switches.State {
	found := map[string]switches.State{}
	for _, change := range s.changes {
		for _, area := range change.Areas {
			found[change.Feature+"@"+string(area)] = change.Kind.State()
		}
	}
	return found
}

// Records implements switches.Archive.
func (s *store) Records(_ context.Context, features []string, areas []wire.Area) ([]switches.Record, error) {
	var found []switches.Record
	for _, change := range slices.Backward(s.changes) {
		for _, area := range change.Areas {
			if !slices.Contains(features, change.Feature) || !slices.Contains(areas, area) {
				continue
			}
			found = append(found, switches.Record{
				Switch:  switches.Switch{Feature: change.Feature, Area: area, State: change.Kind.State()},
				Version: change.StateVersion, ChangedBy: change.Person, ConfirmedBy: change.Second,
				Changed: change.Time, Kept: change.Reason,
			})
		}
	}
	return found, nil
}

// Challenge implements switches.Archive.
func (s *store) Challenge(_ context.Context, id wire.ID) (*switches.Challenge, error) {
	if found, kept := s.challenges[id]; kept {
		return &found, nil
	}
	return nil, nil
}

// Waiting implements switches.Archive.
func (s *store) Waiting(_ context.Context, feature string, area wire.Area) ([]*switches.Challenge, error) {
	var found []*switches.Challenge
	for _, one := range s.challenges {
		if one.Feature == feature && slices.Contains(one.Areas, area) && one.Progress == switches.Waiting {
			found = append(found, &one)
		}
	}
	return found, nil
}

// numbers returns the state versions of the changes in their order.
func (s *store) numbers() []int64 {
	numbers := make([]int64, len(s.changes))
	for index, change := range s.changes {
		numbers[index] = change.StateVersion
	}
	return numbers
}

// book is the store inside of one change.
type book struct{ store }

// Position implements switches.Book.
func (b *book) Position(context.Context) (switches.Position, error) { return b.position, nil }

// Move implements switches.Book.
func (b *book) Move(_ context.Context, to switches.Position) error {
	b.position = to
	return nil
}

// Has implements switches.Book.
func (b *book) Has(_ context.Context, entry wire.Hash) (bool, error) {
	return slices.ContainsFunc(b.changes, func(change switches.Change) bool {
		return change.Evidence.Hash == entry
	}), nil
}

// Later implements switches.Book.
func (b *book) Later(_ context.Context, feature string, version int64) ([]switches.Change, error) {
	return slices.DeleteFunc(slices.Clone(b.changes), func(change switches.Change) bool {
		return change.Feature != feature || change.StateVersion < version
	}), nil
}

// Keep implements switches.Book.
func (b *book) Keep(_ context.Context, change switches.Change) error {
	b.changes = append(b.changes, change)
	return nil
}

// KeepChallenge implements switches.Book. Like the database it keeps no text that is not sealed.
func (b *book) KeepChallenge(_ context.Context, kept *switches.Challenge) error {
	if b.challenges == nil {
		b.challenges = map[wire.ID]switches.Challenge{}
	}
	stored := *kept
	stored.Warning, stored.Reason, stored.LastDeactivation = "", "", nil
	b.challenges[kept.ID] = stored
	return nil
}

// AreasWith implements switches.Book.
func (b *book) AreasWith(_ context.Context, feature string) ([]wire.Area, error) {
	var areas []wire.Area
	for _, change := range b.changes {
		for _, area := range change.Areas {
			on := b.states()[feature+"@"+string(area)] == switches.On
			if change.Feature == feature && on && !slices.Contains(areas, area) {
				areas = append(areas, area)
			}
		}
	}
	return areas, nil
}

// seal is a key service that marks a text instead of sealing it, unless it is missing.
type seal struct{ missing bool }

// Seal implements switches.Texts.
func (s *seal) Seal(_ context.Context, text string) (switches.Text, error) {
	if s.missing {
		return switches.Text{}, errLost
	}
	return switches.Text{Hash: wire.SHA256([]byte(text)), Sealed: []byte("sealed " + text)}, nil
}

// Open implements switches.Texts.
func (s *seal) Open(_ context.Context, text switches.Text) (string, error) {
	return strings.TrimPrefix(string(text.Sealed), "sealed "), nil
}

// release returns a catalogue with the given features.
func release(version string, features ...string) *switches.Catalogue {
	made := &switches.Catalogue{Version: version}
	for _, id := range features {
		made.Features = append(made.Features, switches.Feature{ID: id, EnforcedBy: []string{"k09"}})
	}
	return made
}

// run fails the test when an error is not the expected one.
func run(t *testing.T, err, expected error) {
	t.Helper()
	if !errors.Is(err, expected) {
		t.Fatalf("error %v, expected %v", err, expected)
	}
}
