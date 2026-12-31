// Tests of the work that waits: everybody gets something else to do, and nothing is lost.

package records_test

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// take takes work of a kind on for an hour. Without expected work there must be none.
func take(t *testing.T, database *records.Database, work knowledge.Work, expected bool) knowledge.Job {
	t.Helper()
	job, err := database.Take(t.Context(), work, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if (job != nil) != expected {
		t.Fatalf("the work is %+v", job)
	}
	if job == nil {
		return knowledge.Job{}
	}
	return *job
}

// pending checks how much work of a kind is left.
func pending(t *testing.T, database *records.Database, work knowledge.Work, waiting, givenUp int) {
	t.Helper()
	left, err := database.Pending(t.Context())
	if err != nil || left[work] != (knowledge.Pending{Waiting: waiting, GivenUp: givenUp}) {
		t.Errorf("%s: %+v is left, %v", work, left[work], err)
	}
}

// putBack gives work back.
func putBack(t *testing.T, database *records.Database, job knowledge.Job, setback knowledge.Setback) {
	t.Helper()
	if err := database.PutBack(t.Context(), job, setback); err != nil {
		t.Fatal(err)
	}
}

func TestEverybodyGetsOtherWork(t *testing.T) {
	database, wiki := known(t)
	taken := map[wire.ID]bool{}
	for _, name := range []string{"a", "b", "c"} {
		save(t, database, wiki, name, wire.SHA256([]byte(name)))
	}
	for range 3 {
		job := take(t, database, knowledge.Derive, true)
		if job.Work != knowledge.Derive || job.Revision != 1 || job.Attempt != 1 || taken[job.Object] {
			t.Errorf("job %+v after %v", job, taken)
		}
		taken[job.Object] = true
	}
	take(t, database, knowledge.Derive, false)
	pending(t, database, knowledge.Derive, 3, 0)
	pending(t, database, knowledge.Remove, 0, 0)
}

func TestEveryKindOfWorkIsTakenOnItsOwn(t *testing.T) {
	database, wiki := known(t)
	object := save(t, database, wiki, item, wire.SHA256([]byte("content"))).object.ID
	take(t, database, knowledge.Embed, false)
	if err := database.Order(t.Context(), knowledge.Embed, object, 1); err != nil {
		t.Fatal(err)
	}
	// Vectors do not count as a backlog that stops the intake.
	if waiting, err := database.Backlog(t.Context(), 10); err != nil || waiting != 1 {
		t.Errorf("%d pieces of work wait, %v", waiting, err)
	}
	if job := take(t, database, knowledge.Embed, true); job.Work != knowledge.Embed || job.Object != object {
		t.Errorf("job %+v", job)
	}
	take(t, database, knowledge.Embed, false)
	take(t, database, knowledge.Derive, true)
}

func TestWhatBecomesOfFailedWork(t *testing.T) {
	database, wiki := known(t)
	save(t, database, wiki, item, wire.SHA256([]byte("content")))
	first := take(t, database, knowledge.Derive, true)
	putBack(t, database, first, knowledge.Setback{Failure: "k09.unavailable.provider", Excused: true})
	second := take(t, database, knowledge.Derive, true)
	putBack(t, database, second, knowledge.Setback{Failure: "k09.internal.unexpected"})
	third := take(t, database, knowledge.Derive, true)
	if second.Attempt != 1 || third.Attempt != 2 {
		t.Errorf("attempts %d and %d", second.Attempt, third.Attempt)
	}
	// Whoever comes too late changes nothing.
	putBack(t, database, first, knowledge.Setback{Final: true})
	if err := database.Finish(t.Context(), second); err != nil {
		t.Fatal(err)
	}
	pending(t, database, knowledge.Derive, 1, 0)
	putBack(t, database, third, knowledge.Setback{Pause: time.Hour})
	take(t, database, knowledge.Derive, false)
	pending(t, database, knowledge.Derive, 1, 0)
	if err := database.Order(t.Context(), knowledge.Derive, third.Object, 1); err != nil {
		t.Fatal(err)
	}
	again := take(t, database, knowledge.Derive, true)
	if again.Attempt != 1 {
		t.Errorf("work that was ordered again has %d attempts", again.Attempt)
	}
	putBack(t, database, again, knowledge.Setback{Final: true})
	take(t, database, knowledge.Derive, false)
	pending(t, database, knowledge.Derive, 0, 1)
}

func TestWorkThatTakesTooLongIsGivenToOthers(t *testing.T) {
	database, wiki := known(t)
	save(t, database, wiki, item, wire.SHA256([]byte("content")))
	slow, err := database.Take(t.Context(), knowledge.Derive, 0)
	if err != nil || slow == nil {
		t.Fatalf("the work is %+v, %v", slow, err)
	}
	other := take(t, database, knowledge.Derive, true)
	if slow.Ticket == other.Ticket || other.Attempt != 2 {
		t.Errorf("first %+v, then %+v", slow, other)
	}
	finish := func(job knowledge.Job, left int) {
		t.Helper()
		if err := database.Finish(t.Context(), job); err != nil {
			t.Fatal(err)
		}
		pending(t, database, knowledge.Derive, left, 0)
	}
	finish(*slow, 1)
	finish(other, 0)
}

func TestWhatTheDatabaseHasLostIsRemovedAsWell(t *testing.T) {
	database, _ := known(t)
	lost := wire.NewID()
	if err := remove(t.Context(), database, lost, knowledge.Erasure); err != nil {
		t.Fatal(err)
	}
	if job := take(t, database, knowledge.Remove, true); job.Object != lost {
		t.Errorf("the work is %+v", job)
	}
}

func TestARemovalWaitsForWorkOnTheObject(t *testing.T) {
	database, wiki := known(t)
	busy := save(t, database, wiki, item, wire.SHA256([]byte("content"))).object.ID
	take(t, database, knowledge.Derive, true)
	idle := save(t, database, wiki, "idle", wire.SHA256([]byte("content"))).object.ID
	for _, object := range []wire.ID{busy, idle} {
		if err := remove(t.Context(), database, object, knowledge.DeletedInSource); err != nil {
			t.Fatal(err)
		}
	}
	job := take(t, database, knowledge.Remove, true)
	if job.Work != knowledge.Remove || job.Object != idle || job.Revision != 0 {
		t.Errorf("first work is %+v", job)
	}
	take(t, database, knowledge.Remove, false)
	pending(t, database, knowledge.Remove, 2, 0)
	pending(t, database, knowledge.Derive, 0, 0)
}
