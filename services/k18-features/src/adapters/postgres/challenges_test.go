// Tests that an activation comes back from the database as it was kept.

package postgres_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

// prepared returns an activation that ends after some time.
func prepared(ends time.Duration, areas ...wire.Area) *switches.Challenge {
	warning := switches.Text{Hash: wire.SHA256([]byte("a warning")), Sealed: []byte(`{"sealed": "a warning"}`)}
	return &switches.Challenge{
		ID: wire.NewID(), Feature: voice, Areas: areas, WarningHash: warning.Hash, KeptWarning: warning,
		Phrase: "activate front.voice in 1 areas", Expires: wire.At(time.Now().Add(ends)), SecondPerson: true,
		PreparedBy: "p-01h2xcejqtf2nbrexx3vqjhp41", Progress: switches.Open,
	}
}

// found reads an activation.
func found(t *testing.T, kept *postgres.Switches, id wire.ID) *switches.Challenge {
	t.Helper()
	read, err := kept.Challenge(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if read != nil {
		read.Expires = wire.At(read.Expires.Time)
	}
	return read
}

func TestAnActivationIsKeptWithItsProgress(t *testing.T) {
	kept, _ := open(t)
	one := prepared(time.Hour, "works", "trade")
	keep := func() {
		change(t, kept, func(book switches.Book) error { return book.KeepChallenge(t.Context(), one) })
	}
	keep()
	if read := found(t, kept, one.ID); !reflect.DeepEqual(read, one) {
		t.Errorf("found    %+v\nexpected %+v", read, one)
	}
	one.Progress, one.Refusals, one.Jurisdictions = switches.Waiting, 2, []string{"EE"}
	one.KeptReason = switches.Text{Hash: wire.SHA256([]byte("a reason")), Sealed: []byte(`{"sealed": "a reason"}`)}
	one.Expires = wire.At(one.Expires.Add(time.Hour))
	keep()
	if read := found(t, kept, one.ID); !reflect.DeepEqual(read, one) {
		t.Errorf("found    %+v\nexpected %+v", read, one)
	}
	if read := found(t, kept, wire.NewID()); read != nil {
		t.Errorf("found %+v", read)
	}
}

func TestOnlyWhatASecondPersonCanConfirmIsWaiting(t *testing.T) {
	kept, _ := open(t)
	waiting, late := prepared(time.Hour, "works"), prepared(-time.Hour, "works")
	waiting.Progress, late.Progress = switches.Waiting, switches.Waiting
	change(t, kept, func(book switches.Book) error {
		for _, one := range []*switches.Challenge{waiting, late, prepared(time.Hour, "works")} {
			if err := book.KeepChallenge(t.Context(), one); err != nil {
				return err
			}
		}
		return nil
	})
	for area, expected := range map[wire.Area]int{"works": 1, "trade": 0} {
		listed, err := kept.Waiting(t.Context(), voice, area)
		if err != nil || len(listed) != expected {
			t.Errorf("%d wait in %s, %v", len(listed), area, err)
		}
	}
}
