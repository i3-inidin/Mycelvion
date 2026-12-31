// Tests of the changes of a session, with everything that belongs to them.

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

func TestAChangeIsKeptWithAllThatBelongsToIt(t *testing.T) {
	stage := open(t)
	made := stage.begins("first")
	words := session.NewText("To which Ben?")
	changed := stage.changes(made.ID, func(changed *session.Session) error {
		return changed.Hear(words.ID, stage.now())
	}, words)
	if changed.Revision != made.Revision+1 {
		t.Errorf("revision %d after %d", changed.Revision, made.Revision)
	}
	found, err := stage.ByKey(t.Context(), "first")
	if err != nil || !reflect.DeepEqual(found, changed) {
		t.Errorf("%+v\nbecame\n%+v, %v", changed, found, err)
	}
	steps, err := stage.Steps(t.Context(), made.ID, made.Revision)
	if err != nil || len(steps) != 1 || steps[0].Kind != session.Message {
		t.Errorf("%+v, %v", steps, err)
	}
	if steps, err = stage.Steps(t.Context(), made.ID, changed.Revision); err != nil || len(steps) != 0 {
		t.Errorf("steps that nobody has changed: %+v, %v", steps, err)
	}
	news, err := stage.News(t.Context(), made.ID, 0)
	if err != nil || len(news) != 1 || news[0].Text != words.ID {
		t.Errorf("%+v, %v", news, err)
	}
	stage.changes(made.ID, func(changed *session.Session) error {
		changed.End(session.Stopped, stage.now())
		return nil
	})
	if open := stage.count("SELECT count(*) FROM closing WHERE session = $1", string(made.ID)); open != 3 {
		t.Errorf("%d things to close", open)
	}
	want := []session.Fact{{Change: session.Began}, {Change: session.Over}}
	if !slices.Equal(stage.heard, want) {
		t.Errorf("others heard %+v", stage.heard)
	}
}

func TestAnErrorChangesNothing(t *testing.T) {
	stage := open(t)
	made := stage.starts()
	unchanged := func(what string) {
		t.Helper()
		found, err := stage.ByID(t.Context(), made.ID)
		if err != nil || found.Revision != 1 || found.State != session.Starting {
			t.Errorf("%s: %+v, %v", what, found, err)
		}
	}
	refusal := errors.New("not now")
	_, err := stage.Change(t.Context(), made.ID, func(changed *session.Session) error {
		changed.End(session.Failed, stage.now())
		return refusal
	})
	if !errors.Is(err, refusal) {
		t.Errorf("%v", err)
	}
	unchanged("an error of the change")
	stage.broken = refusal
	_, err = stage.Change(t.Context(), made.ID, func(changed *session.Session) error {
		return changed.Work(stage.now())
	})
	if !errors.Is(err, refusal) {
		t.Errorf("%v", err)
	}
	unchanged("an error of the journal")
	if _, err = stage.ByID(t.Context(), wire.NewID()); !errors.Is(err, postgres.ErrUnknown) {
		t.Errorf("a session that does not exist: %v", err)
	}
}

func TestSomeErrorsAreRemembered(t *testing.T) {
	stage := open(t)
	made := stage.begins("honest")
	_, err := stage.Change(t.Context(), made.ID, func(changed *session.Session) error {
		return changed.Open(ticket, session.Key{Public: "public", Thumbprint: "thief"}, stage.now())
	})
	if !errors.Is(err, session.ErrStolen) {
		t.Fatalf("%v", err)
	}
	if found, err := stage.ByID(t.Context(), made.ID); err != nil || found.State != session.Ended {
		t.Errorf("after a theft: %+v, %v", found, err)
	}
}

func TestAKeyOpensOneSession(t *testing.T) {
	stage := open(t)
	stage.begins("shared")
	_, err := stage.Change(t.Context(), stage.starts().ID, func(changed *session.Session) error {
		return changed.Open(ticket, session.Key{Public: "public", Thumbprint: "shared"}, stage.now())
	})
	if !errors.Is(err, postgres.ErrKeyInUse) {
		t.Errorf("%v", err)
	}
	if _, err = stage.ByKey(t.Context(), ""); !errors.Is(err, postgres.ErrUnknown) {
		t.Errorf("a session without a key is found: %v", err)
	}
}

func TestChangesWaitForEachOther(t *testing.T) {
	stage := open(t)
	made := stage.begins("busy")
	var together sync.WaitGroup
	for range 10 {
		together.Go(func() {
			words := session.NewText("One more thing.")
			_, err := stage.Change(t.Context(), made.ID, func(changed *session.Session) error {
				return changed.Hear(words.ID, stage.now())
			}, words)
			if err != nil {
				t.Error(err)
			}
		})
	}
	together.Wait()
	found, err := stage.ByID(t.Context(), made.ID)
	if err != nil || found.Told != 10 || found.Revision != made.Revision+10 {
		t.Errorf("%+v, %v", found, err)
	}
}

func TestSessionsAreFoundByWhatTheyBelongTo(t *testing.T) {
	stage := open(t)
	declaration := wire.NewID()
	made := stage.begins("linked")
	made = stage.changes(made.ID, func(changed *session.Session) error {
		changed.Pending = append(changed.Pending, declaration)
		return nil
	})
	names := map[postgres.Link]string{
		postgres.Agent: string(made.Agent), postgres.Delegation: string(made.Delegation),
		postgres.Runtime: string(made.Right.Runtime), postgres.Grant: string(made.Right.Grant),
		postgres.Declaration: string(declaration),
	}
	expect := func(want ...wire.ID) {
		t.Helper()
		for link, name := range names {
			if found, err := stage.With(t.Context(), link, name); err != nil || !slices.Equal(found, want) {
				t.Errorf("%d: %v, %v", link, found, err)
			}
		}
	}
	expect(made.ID)
	due, err := stage.Due(t.Context(), stage.now().Add(time.Minute), 10)
	if err != nil || !slices.Equal(due, []wire.ID{made.ID}) {
		t.Errorf("without a sign for a minute: %v, %v", due, err)
	}
	stage.changes(made.ID, func(changed *session.Session) error {
		changed.End(session.Done, stage.now())
		return nil
	})
	expect()
}

func TestWhoeverWaitsSeesTheChange(t *testing.T) {
	stage := open(t)
	made := stage.starts()
	watcher := postgres.NewWatcher(stage.Sessions, 5*time.Millisecond)
	running, stop := context.WithCancel(t.Context())
	done := make(chan error)
	go func() { done <- watcher.Run(running) }()

	short, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if watcher.After(short, made.ID, made.Revision) {
		t.Error("somebody sees a change that did not happen")
	}
	long, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var together sync.WaitGroup
	for _, known := range []int64{0, made.Revision, made.Revision} {
		together.Go(func() {
			if !watcher.After(long, made.ID, known) {
				t.Errorf("nobody has said that there is something after revision %d", known)
			}
		})
	}
	stage.changes(made.ID, func(changed *session.Session) error { return changed.Work(stage.now()) })
	together.Wait()
	stop()
	if err := <-done; err != nil {
		t.Error(err)
	}
}
