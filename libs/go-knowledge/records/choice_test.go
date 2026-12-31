// Tests of the work that no model was allowed to do: when it gets its next turn.

package records_test

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// choice returns what is known about the models.
func choice(t *testing.T, database *records.Database) knowledge.Choice {
	t.Helper()
	known, err := database.Choice(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return known
}

// changed notes a change of the models.
func changed(t *testing.T, database *records.Database, settling time.Duration) {
	t.Helper()
	if err := database.ChoiceChanged(t.Context(), settling); err != nil {
		t.Fatal(err)
	}
}

// embedding returns a database with work on vectors that somebody has taken on.
func embedding(t *testing.T) (*records.Database, knowledge.Job) {
	t.Helper()
	database, wiki := known(t)
	object := save(t, database, wiki, item, wire.SHA256([]byte("content"))).object.ID
	if err := database.Order(t.Context(), knowledge.Embed, object, 1); err != nil {
		t.Fatal(err)
	}
	return database, take(t, database, knowledge.Embed, true)
}

// refusal is what becomes of work that was refused under a choice.
func refusal(under knowledge.Choice) knowledge.Setback {
	return knowledge.Setback{Failure: "k09.forbidden.denied", Pause: time.Hour, Excused: true, Refused: under}
}

// left checks what is left of the vectors.
func left(t *testing.T, database *records.Database, expected knowledge.Pending) {
	t.Helper()
	all, err := database.Pending(t.Context())
	if err != nil || all[knowledge.Embed] != expected {
		t.Errorf("%+v is left, %v", all[knowledge.Embed], err)
	}
}

func TestRefusedWorkComesAgainWithAChange(t *testing.T) {
	database, job := embedding(t)
	before := choice(t, database)
	if before != (knowledge.Choice{Change: 1, Settled: true}) {
		t.Errorf("at the beginning %+v", before)
	}
	putBack(t, database, job, refusal(before))
	take(t, database, knowledge.Embed, false)
	left(t, database, knowledge.Pending{Refused: 1})
	changed(t, database, 0)
	if now := choice(t, database); now != (knowledge.Choice{Change: 2, Settled: true}) {
		t.Errorf("after a change %+v", now)
	}
	// Nobody has a model for it before somebody has asked.
	left(t, database, knowledge.Pending{Refused: 1})
	if again := take(t, database, knowledge.Embed, true); again.Attempt != 1 {
		t.Errorf("the refusal counts as attempt %d", again.Attempt)
	}
	left(t, database, knowledge.Pending{Waiting: 1})
}

func TestAChangeDuringTheWorkIsNotMissed(t *testing.T) {
	database, job := embedding(t)
	before := choice(t, database)
	changed(t, database, 0)
	putBack(t, database, job, refusal(before))
	take(t, database, knowledge.Embed, true)
}

func TestAChangeSettlesFirst(t *testing.T) {
	database, job := embedding(t)
	putBack(t, database, job, refusal(choice(t, database)))
	changed(t, database, 4*time.Second)
	take(t, database, knowledge.Embed, false)
	// A change that is in effect at once does not make the other one so.
	changed(t, database, 0)
	during := choice(t, database)
	if during != (knowledge.Choice{Change: 3}) {
		t.Fatalf("meanwhile %+v", during)
	}
	take(t, database, knowledge.Embed, false)
	time.Sleep(4 * time.Second)
	// Whoever asked before it had settled does not wait for the whole pause.
	putBack(t, database, take(t, database, knowledge.Embed, true), refusal(during))
	take(t, database, knowledge.Embed, true)
}

func TestOnlyRefusedWorkComesAgainWithAChange(t *testing.T) {
	database, job := embedding(t)
	putBack(t, database, job, knowledge.Setback{Failure: "k09.internal.unexpected", Pause: time.Hour})
	changed(t, database, 0)
	take(t, database, knowledge.Embed, false)
	left(t, database, knowledge.Pending{Waiting: 1})
}

func TestWorkThatIsOrderedAgainIsNotRefused(t *testing.T) {
	database, job := embedding(t)
	putBack(t, database, job, refusal(choice(t, database)))
	if err := database.Order(t.Context(), knowledge.Embed, job.Object, 1); err != nil {
		t.Fatal(err)
	}
	left(t, database, knowledge.Pending{Waiting: 1})
	take(t, database, knowledge.Embed, true)
}
