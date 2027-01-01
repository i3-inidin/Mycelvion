// Tests of what ended sessions leave, and of their deletion.

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// passes moves the clock.
func (s *stage) passes(span time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = s.clock.Add(span)
}

// ends ends a session.
func (s *stage) ends(id wire.ID) {
	s.t.Helper()
	s.changes(id, func(changed *session.Session) error {
		changed.End(session.Done, s.now())
		return nil
	})
}

// asTest makes a start that of a test. K08 names no area and nobody, and a test waits for nobody.
func asTest(start *session.Start) {
	start.Mode, start.Starter = session.Test, session.Starter{Component: "k08"}
	start.Case = &session.Case{TestRun: wire.NewID(), Name: "first", Repetition: 1, Model: "large-3"}
	start.Area, start.Person, start.Agent, start.Deployment, start.Delegation = "", "", "", "", ""
	start.Mandate, start.Limits.Wait = session.Mandate{}, 0
}

func TestWhatIsLeftIsClosedUntilItHasWorked(t *testing.T) {
	stage := open(t)
	stage.ends(stage.starts().ID)
	broken, calls := errors.New("not now"), 0
	work := func(_ context.Context, left session.Closing) error {
		if calls++; left.Kind != session.SandboxOpen || left.Name != "place" {
			t.Errorf("%+v", left)
		}
		return broken
	}
	if found, err := stage.Close(t.Context(), work); !found || !errors.Is(err, broken) {
		t.Errorf("%v, %v", found, err)
	}
	if found, err := stage.Close(t.Context(), work); found || err != nil {
		t.Errorf("at once again: %v, %v", found, err)
	}
	// The stage has an Open of its own, that of the box.
	if since, err := stage.Sessions.Open(t.Context()); err != nil || !since.Equal(stage.now()) {
		t.Errorf("open since %s, %v", since, err)
	}
	stage.passes(time.Second)
	broken = nil
	if found, err := stage.Close(t.Context(), work); !found || err != nil || calls != 2 {
		t.Errorf("%v, %v after %d calls", found, err, calls)
	}
	if since, err := stage.Sessions.Open(t.Context()); err != nil || !since.IsZero() {
		t.Errorf("open since %s, %v", since, err)
	}
}

func TestOldTestsAreForgotten(t *testing.T) {
	stage := open(t)
	old, left, other := stage.starts(asTest), stage.starts(asTest), stage.starts()
	runs := stage.starts(asTest)
	if found, err := stage.Running(t.Context(), session.Test); err != nil || len(found) != 3 {
		t.Errorf("%v, %v", found, err)
	}
	done := func(context.Context, session.Closing) error { return nil }
	for _, ended := range []wire.ID{old.ID, other.ID} {
		stage.ends(ended)
		if found, err := stage.Close(t.Context(), done); !found || err != nil {
			t.Fatalf("%v, %v", found, err)
		}
	}
	stage.ends(left.ID)
	needed, err := stage.Needed(t.Context(), []wire.ID{old.ID, left.ID, runs.ID, wire.NewID()})
	slices.Sort(needed)
	want := []wire.ID{left.ID, runs.ID}
	if slices.Sort(want); err != nil || !slices.Equal(needed, want) {
		t.Errorf("%v, %v", needed, err)
	}
	if gone, err := stage.Forget(t.Context(), session.Test, stage.now(), 10); err != nil || gone != 0 {
		t.Errorf("%d are gone at once, %v", gone, err)
	}
	stage.passes(time.Hour)
	if gone, err := stage.Forget(t.Context(), session.Test, stage.now(), 10); err != nil || gone != 1 {
		t.Errorf("%d are gone, %v", gone, err)
	}
	if _, err := stage.ByID(t.Context(), old.ID); !errors.Is(err, session.ErrUnknown) {
		t.Errorf("the old test: %v", err)
	}
	if texts := stage.count("SELECT count(*) FROM said WHERE session = $1", string(old.ID)); texts != 0 {
		t.Errorf("%d texts of the old test", texts)
	}
}
