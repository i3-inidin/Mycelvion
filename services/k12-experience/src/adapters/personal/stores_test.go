// Tests of the end of a store. What people do with their stores is tested with the running unit.

package personal_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/personal"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/entries"
)

const person = "p-01h2xcejqtf2nbrexx3vqjhp41"

// vault answers every destruction of a ring in the same way.
type vault struct {
	personal.Keys

	made   keys.Certificate
	answer error
}

func (v vault) DestroyRing(context.Context, keys.Ring, keys.Destruction) (keys.Certificate, error) {
	return v.made, v.answer
}

// rows has the store of one person, sealed with the second version of their key, and counts how often it is
// deleted.
type rows struct {
	personal.Rows

	deleted int
}

func (r *rows) Personal(context.Context, wire.Pseudonym) (entries.Store, bool, error) {
	return entries.Store{Key: "k12.user/" + person + "@2"}, true, nil
}

func (r *rows) DeletePersonal(context.Context, wire.Pseudonym, wire.ID) error {
	r.deleted++
	return nil
}

// A store goes when nobody can open it ever again, and not before.
func TestAStoreGoesAfterItsRing(t *testing.T) {
	own, k18 := servicetest.Catalogue(t, "k12"), servicetest.Catalogue(t, "k18")
	received := func(code string) error {
		return own.New("internal.unexpected", problem.WithCause(k18.New(code)))
	}
	certificate := func(state string, versions ...int64) keys.Certificate {
		return keys.Certificate{State: state, Versions: versions}
	}
	proven := func(versions ...int64) keys.Certificate {
		made := certificate(keys.Executed, versions...)
		made.Evidence = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("k18.key.destroyed"))}
		return made
	}
	var none keys.Certificate
	for name, each := range map[string]struct {
		made    keys.Certificate
		answer  error
		deleted int
		reason  error
	}{
		"destroyed and proven": {proven(1, 2), nil, 1, nil},
		"not proven":           {certificate(keys.Executed, 1, 2), nil, 0, personal.ErrUnproven},
		"only locked":          {certificate(keys.Requested, 2), nil, 0, personal.ErrUnproven},
		"cannot be destroyed":  {certificate(keys.Failed, 2), nil, 0, personal.ErrUnproven},
		"lost by K18":          {none, received("invalid.not_found"), 0, personal.ErrNoRing},
		"only older versions":  {proven(1), nil, 0, personal.ErrNoRing},
		"K18 halted":           {none, received("halted.provider"), 0, nil},
		"no connection":        {none, errors.New("no connection"), 0, nil},
	} {
		kept := &rows{}
		service := vault{made: each.made, answer: each.answer}
		stores := personal.New(service, kept, slog.New(slog.DiscardHandler), time.Now)
		err := stores.End(t.Context(), person, wire.NewID(), time.Now())
		if kept.deleted != each.deleted || (err == nil) != (each.deleted == 1) {
			t.Errorf("%s: %d deleted, %v", name, kept.deleted, err)
		}
		for _, reason := range []error{personal.ErrUnproven, personal.ErrNoRing} {
			if errors.Is(err, reason) != (each.reason == reason) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}
