// Tests of new sessions: once for each request, and only as many as have a place.

package postgres_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

func TestTheSameRequestStartsOneSession(t *testing.T) {
	stage := open(t)
	var together sync.WaitGroup
	var mu sync.Mutex
	started, ids := 0, map[wire.ID]bool{}
	for range 8 {
		order := stage.order("once")
		together.Go(func() {
			made, isNew, err := stage.Start(t.Context(), order)
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			ids[made.ID] = true
			if isNew {
				started++
			}
		})
	}
	together.Wait()
	if started != 1 || len(ids) != 1 {
		t.Errorf("%d sessions with %d names", started, len(ids))
	}
	other := stage.order("once", func(start *session.Start) { start.Order.Hash = wire.SHA256([]byte("other")) })
	if _, _, err := stage.Start(t.Context(), other); !errors.Is(err, session.ErrOtherRequest) {
		t.Errorf("another request with the same key: %v", err)
	}
	somebody := stage.order("once", func(start *session.Start) { start.Starter.Person = "" })
	if _, isNew, err := stage.Start(t.Context(), somebody); err != nil || !isNew {
		t.Errorf("the same key of somebody else: %v", err)
	}
}

func TestThereAreOnlySoManyPlaces(t *testing.T) {
	stage := open(t)
	deployment := wire.NewID()
	with := func(places session.Places, mode session.Mode) func(*session.Start) {
		return func(start *session.Start) {
			start.Deployment, start.Places, start.Mode = deployment, places, mode
		}
	}
	first := stage.starts(with(session.Places{}, session.Interactive))
	stage.starts(with(session.Places{Deployment: 2, Area: 2, All: 2}, session.Workflow))
	for name, places := range map[string]session.Places{
		"deployment": {Deployment: 2}, "area": {Area: 2}, "installation": {All: 2},
	} {
		order := stage.order(name, with(places, session.Interactive))
		if _, _, err := stage.Start(t.Context(), order); !errors.Is(err, session.ErrFull) {
			t.Errorf("%s: %v", name, err)
		}
	}
	stage.starts(with(session.Places{Deployment: 3, Area: 1, All: 1}, session.Triggered))
	// Four would run then, although it would be the first test.
	test := stage.order("test", with(session.Places{All: 1, Total: 3}, session.Test))
	if _, _, err := stage.Start(t.Context(), test); !errors.Is(err, session.ErrFull) {
		t.Errorf("a test does not wait behind all others: %v", err)
	}
	stage.changes(first.ID, func(changed *session.Session) error {
		changed.End(session.Done, stage.now())
		return nil
	})
	stage.starts(with(session.Places{Deployment: 3, Area: 2, All: 2}, session.Interactive))
}

func TestWhatWasSaidIsSealed(t *testing.T) {
	stage := open(t)
	made := stage.starts()
	if found := stage.count("SELECT count(*) FROM said WHERE sealed::text LIKE '%' || $1 || '%'", request); found != 0 {
		t.Error("everybody who reads the database reads the request")
	}
	said, err := stage.Said(t.Context(), made.ID, made.Input.Text, wire.NewID())
	if err != nil || len(said) != 1 || said[made.Input.Text] != request {
		t.Errorf("%q, %v", said, err)
	}
	other := stage.starts()
	if said, err = stage.Said(t.Context(), other.ID, made.Input.Text); err != nil || len(said) != 0 {
		t.Errorf("a text of another session: %q, %v", said, err)
	}
	definition, err := stage.Definition(t.Context(), made.Definition)
	if err != nil || string(definition) != "{}" {
		t.Errorf("%s, %v", definition, err)
	}
}
