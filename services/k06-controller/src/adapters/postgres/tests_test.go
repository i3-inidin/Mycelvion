// Tests of what only sessions of mode test have in the database.

package postgres_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

func TestACaseAndItsErrorAreKept(t *testing.T) {
	stage := open(t)
	about := session.Case{TestRun: wire.NewID(), Name: "late-order", Repetition: 3, Model: "large-3"}
	made := stage.starts(asTest, func(start *session.Start) { start.Case = &about })
	changed := stage.changes(made.ID, func(changed *session.Session) error {
		changed.Break("k10.unavailable.providers", stage.now())
		return nil
	})
	found, err := stage.ByID(t.Context(), made.ID)
	if err != nil || !reflect.DeepEqual(found, changed) {
		t.Fatalf("%+v\nbecame\n%+v, %v", changed, found, err)
	}
	if *found.Case != about || found.Error != "k10.unavailable.providers" || found.EndReason != session.Failed {
		t.Errorf("%+v, %q, %s", found.Case, found.Error, found.EndReason)
	}
}

func TestStepsKeepWhatTheyWereAbout(t *testing.T) {
	stage := open(t)
	about := func(start *session.Start) { start.Case.Skills = true }
	made := stage.starts(asTest, about)
	question, reply, refused := session.NewText("When?"), session.NewText("On Tuesday."), session.NewText("Where?")
	changed := stage.changes(made.ID, func(changed *session.Session) error {
		now := stage.now()
		return errors.Join(
			changed.Open(ticket, session.Key{Public: "public", Thumbprint: "of a test"}, now), changed.Work(now),
			changed.Reply(question.ID, reply.ID, now), changed.Alone(refused.ID, "forbidden.denied", now))
	}, question, reply, refused)
	if found, err := stage.ByID(t.Context(), made.ID); err != nil || !reflect.DeepEqual(found, changed) ||
		found.Replies != 1 || !found.Case.Skills {
		t.Errorf("%+v\nbecame\n%+v, %v", changed, found, err)
	}
	steps, err := stage.Steps(t.Context(), made.ID, 0)
	if err != nil || len(steps) != 2 {
		t.Fatalf("%+v, %v", steps, err)
	}
	kept := []string{string(steps[0].Text), steps[0].By, string(steps[1].Text), steps[1].By, steps[1].Reason}
	if !slices.Equal(kept, []string{
		string(question.ID), "", string(refused.ID), session.ByOther, "k06.forbidden.denied",
	}) {
		t.Errorf("%+v", steps)
	}
	said, err := stage.Said(t.Context(), made.ID, question.ID, reply.ID, refused.ID)
	words := []string{said[question.ID], said[reply.ID], said[refused.ID]}
	if err != nil || !slices.Equal(words, []string{"When?", "On Tuesday.", "Where?"}) {
		t.Errorf("%q, %v", words, err)
	}
	if news, err := stage.News(t.Context(), made.ID, 0); err != nil || len(news) != 1 || news[0].Text != reply.ID {
		t.Errorf("%+v, %v", news, err)
	}
}
