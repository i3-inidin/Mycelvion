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
)

// vault answers every destruction of a ring in the same way.
type vault struct {
	personal.Keys

	answer error
}

func (v vault) DestroyRing(context.Context, keys.Ring, keys.Destruction) (keys.Certificate, error) {
	return keys.Certificate{}, v.answer
}

// rows counts the stores that are deleted.
type rows struct {
	personal.Rows

	deleted int
}

func (r *rows) DeletePersonal(context.Context, wire.Pseudonym, wire.ID) error {
	r.deleted++
	return nil
}

// A store goes when nobody can open it any more, and not before.
func TestAStoreGoesAfterItsRing(t *testing.T) {
	own, k18 := servicetest.Catalogue(t, "k12"), servicetest.Catalogue(t, "k18")
	received := func(code string) error {
		return own.New("internal.unexpected", problem.WithCause(k18.New(code)))
	}
	for name, each := range map[string]struct {
		answer  error
		deleted int
	}{
		"destroyed":     {nil, 1},
		"not there":     {received("invalid.not_found"), 1},
		"K18 halted":    {received("halted.provider"), 0},
		"no connection": {errors.New("no connection"), 0},
	} {
		kept := &rows{}
		stores := personal.New(vault{answer: each.answer}, kept, slog.New(slog.DiscardHandler), time.Now)
		err := stores.End(t.Context(), "p-01h2xcejqtf2nbrexx3vqjhp41", wire.NewID(), time.Now())
		if kept.deleted != each.deleted || (err == nil) != (each.deleted == 1) {
			t.Errorf("%s: %d deleted, %v", name, kept.deleted, err)
		}
	}
}
