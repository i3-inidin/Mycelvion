// Tests that the database gives back what it was told to keep.

package postgres_test

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

const voice = "front.voice"

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// events keeps what was announced.
type events []switches.Change

// Announce implements postgres.Announcer.
func (e *events) Announce(_ context.Context, _ pgx.Tx, change switches.Change) error {
	*e = append(*e, change)
	return nil
}

// open returns an empty database.
func open(t *testing.T) (*postgres.Switches, *events) {
	t.Helper()
	announced := &events{}
	return postgres.New(storetest.Open(t, servicetest.New(t), os.DirFS("migrations")), announced), announced
}

// change runs work as one change and fails the test when it does not succeed.
func change(t *testing.T, kept *postgres.Switches, work func(book switches.Book) error) {
	t.Helper()
	if err := kept.Open(t.Context(), work); err != nil {
		t.Fatal(err)
	}
}

func TestAChangeIsKeptWithWhoMadeItAndWhy(t *testing.T) {
	kept, announced := open(t)
	reason := switches.Text{Hash: wire.SHA256([]byte("a reason")), Sealed: []byte(`{"sealed": "a reason"}`)}
	proof := wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("an entry"))}
	made := switches.Change{
		Entry: switches.Entry{
			Feature: voice, Areas: []wire.Area{"works", "trade"}, Kind: switches.Activated, StateVersion: 3,
			WarningHash: wire.SHA256([]byte("a warning")), ReasonHash: reason.Hash, Jurisdictions: []string{"DE", "EE"},
		},
		Decision: switches.Decision{Person: "p-01h2xcejqtf2nbrexx3vqjhp41", Reason: reason},
		Evidence: proof, Time: wire.Now(),
	}
	change(t, kept, func(book switches.Book) error { return book.Keep(t.Context(), made) })
	found, err := kept.Records(t.Context(), []string{voice, "front.agents"}, []wire.Area{"works"})
	if err != nil || len(found) != 1 || len(*announced) != 1 {
		t.Fatalf("%d records, %d events, %v", len(found), len(*announced), err)
	}
	found[0].Changed = wire.At(found[0].Changed.Time)
	if expected := (switches.Record{
		Switch:  switches.Switch{Feature: voice, Area: "works", State: switches.On},
		Version: 3, Changed: made.Time, ChangedBy: made.Person, Jurisdictions: made.Jurisdictions,
		WarningHash: made.WarningHash, Evidence: proof, Kept: reason,
	}); !reflect.DeepEqual(found[0], expected) {
		t.Errorf("found    %+v\nexpected %+v", found[0], expected)
	}
}

// It was over when it came to light, so it is known, but nobody hears of it.
func TestAnActivationWithoutAnAreaIsOnlyKnown(t *testing.T) {
	kept, announced := open(t)
	late := switches.Change{
		Entry:    switches.Entry{Feature: voice, Kind: switches.Activated, StateVersion: 1},
		Evidence: wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte("late"))}, Time: wire.Now(),
	}
	change(t, kept, func(book switches.Book) error { return book.Keep(t.Context(), late) })
	change(t, kept, func(book switches.Book) error {
		if known, err := book.Has(t.Context(), late.Evidence.Hash); err != nil || !known {
			t.Errorf("known %t, %v", known, err)
		}
		return nil
	})
	state, err := kept.States(t.Context(), []string{voice})
	if err != nil || state.Version != 1 || len(state.Switches) > 0 || len(*announced) > 0 {
		t.Errorf("state %+v, %d events, %v", state, len(*announced), err)
	}
}

func TestTheNewestChangeIsTheState(t *testing.T) {
	kept, _ := open(t)
	var last wire.Hash
	for index, kind := range []switches.Kind{switches.Activated, switches.Deactivated, switches.Activated} {
		// The place is the same for all, as it can be in different epochs of the chain.
		proof := wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256(fmt.Appendf(nil, "entry %d", index))}
		last = proof.Hash
		change(t, kept, func(book switches.Book) error {
			return book.Keep(t.Context(), switches.Change{
				Entry: switches.Entry{
					Feature: voice, Areas: []wire.Area{"works"}, Kind: kind, StateVersion: int64(index) + 1,
				},
				Evidence: proof, Time: wire.Now(),
			})
		})
	}
	state, err := kept.States(t.Context(), []string{voice})
	if err != nil || state.Version != 3 || len(state.Switches) != 1 || state.Switches[0].State != switches.On {
		t.Errorf("state %+v, %v", state, err)
	}
	history, err := kept.Records(t.Context(), []string{voice}, []wire.Area{"works"})
	if err != nil || len(history) != 3 || history[0].Version != 3 || history[1].State != switches.Off {
		t.Errorf("history %+v, %v", history, err)
	}
	change(t, kept, func(book switches.Book) error {
		areas, err := book.AreasWith(t.Context(), voice)
		known, _ := book.Has(t.Context(), last)
		if other, _ := book.Has(t.Context(), wire.SHA256([]byte("another"))); len(areas) != 1 || !known || other {
			t.Errorf("on in %v, known %t, another one %t", areas, known, other)
		}
		return err
	})
}

func TestTheChangesFromAVersionOnAreFound(t *testing.T) {
	kept, _ := open(t)
	for index, kind := range []switches.Kind{switches.Activated, switches.Deactivated} {
		change(t, kept, func(book switches.Book) error {
			return book.Keep(t.Context(), switches.Change{
				Entry: switches.Entry{
					Feature: voice, Areas: []wire.Area{"works"}, Kind: kind, StateVersion: int64(index) + 1,
				},
				Evidence: wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte(kind))}, Time: wire.Now(),
			})
		})
	}
	change(t, kept, func(book switches.Book) error {
		later, err := book.Later(t.Context(), voice, 2)
		if len(later) != 1 || later[0].Kind != switches.Deactivated ||
			!slices.Equal(later[0].Areas, []wire.Area{"works"}) {
			t.Errorf("from the second change on %+v", later)
		}
		return err
	})
}
