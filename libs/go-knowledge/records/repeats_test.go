// Tests of the work of an area: what its administrators see, and what they order again.

package records_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// abandon gives up the next work of a kind.
func abandon(t *testing.T, database *records.Database, work knowledge.Work, reason string) knowledge.Job {
	t.Helper()
	job := take(t, database, work, true)
	putBack(t, database, job, knowledge.Setback{Failure: reason, Final: true})
	return job
}

// abandoned checks what was given up in an area.
func abandoned(t *testing.T, database *records.Database, area wire.Area, expected ...knowledge.GivenUp) {
	t.Helper()
	if found, err := database.GivenUp(t.Context(), area); err != nil || !slices.Equal(found, expected) {
		t.Errorf("given up in %s: %+v, %v", area, found, err)
	}
}

func TestWhatWasGivenUpIsKnownAndComesAgain(t *testing.T) {
	database, wiki := known(t)
	for _, name := range []string{"a", "b", "c"} {
		save(t, database, wiki, name, wire.SHA256([]byte(name)))
	}
	const fault = "k09.internal.unexpected"
	abandon(t, database, knowledge.Derive, "unreadable")
	abandon(t, database, knowledge.Derive, "unreadable")
	abandon(t, database, knowledge.Derive, fault)
	broken := knowledge.GivenUp{Work: knowledge.Derive, Source: wiki, Reason: "unreadable", Count: 2}
	failed := knowledge.GivenUp{Work: knowledge.Derive, Source: wiki, Reason: fault, Count: 1}
	abandoned(t, database, area, failed, broken)
	abandoned(t, database, "legal")
	left, err := database.PendingOf(t.Context(), area)
	if err != nil || left[knowledge.Derive] != (knowledge.Pending{GivenUp: 3}) || len(left) != len(knowledge.Works) {
		t.Errorf("%+v is left, %v", left, err)
	}
	for _, step := range []struct {
		in    wire.Area
		which knowledge.WorkSelection
		count int
	}{
		{"legal", knowledge.WorkSelection{}, 0},
		{area, knowledge.WorkSelection{Work: knowledge.Embed}, 0},
		{area, knowledge.WorkSelection{Source: wire.NewID()}, 0},
		{area, knowledge.WorkSelection{Work: knowledge.Derive, Source: wiki, Reason: fault}, 1},
		{area, knowledge.WorkSelection{Reason: fault}, 0},
		{area, knowledge.WorkSelection{}, 2},
	} {
		if count, err := database.Repeat(t.Context(), step.in, step.which); err != nil || count != step.count {
			t.Errorf("%+v in %s orders %d, %v", step.which, step.in, count, err)
		}
	}
	abandoned(t, database, area)
	for range 3 {
		if job := take(t, database, knowledge.Derive, true); job.Attempt != 1 {
			t.Errorf("work that was ordered again has %d attempts", job.Attempt)
		}
	}
}

func TestStatementsThatWereGivenUpNameTheirSpace(t *testing.T) {
	database, first, _ := spaced(t)
	statement := say(t, database, first)
	if err := database.Order(t.Context(), knowledge.Publish, statement.ID, 0); err != nil {
		t.Fatal(err)
	}
	abandon(t, database, knowledge.Publish, "k09.internal.unexpected")
	abandoned(t, database, area, knowledge.GivenUp{
		Work: knowledge.Publish, Space: "handbook", Reason: "k09.internal.unexpected", Count: 1,
	})
	if count, err := database.Repeat(t.Context(), area, knowledge.WorkSelection{Work: knowledge.Publish}); err != nil ||
		count != 1 {
		t.Errorf("%d statements are ordered again, %v", count, err)
	}
}

func TestANewRevisionEndsWhatWasGivenUpBefore(t *testing.T) {
	database, wiki := known(t)
	save(t, database, wiki, item, wire.SHA256([]byte("content")))
	object := abandon(t, database, knowledge.Derive, "unreadable").Object
	if err := database.Order(t.Context(), knowledge.Derive, object, 2); err != nil {
		t.Fatal(err)
	}
	pending(t, database, knowledge.Derive, 1, 0)
	abandon(t, database, knowledge.Derive, "unreadable")
	if err := database.Order(t.Context(), knowledge.Embed, object, 2); err != nil {
		t.Fatal(err)
	}
	pending(t, database, knowledge.Derive, 0, 1)
}

func TestARemovalWaitsForAnAttemptAtAnEarlierRevision(t *testing.T) {
	database, wiki := known(t)
	save(t, database, wiki, item, wire.SHA256([]byte("content")))
	object := abandon(t, database, knowledge.Derive, "unreadable").Object
	if err := database.Order(t.Context(), knowledge.Derive, object, 2); err != nil {
		t.Fatal(err)
	}
	if err := remove(t.Context(), database, object, knowledge.Erasure); err != nil {
		t.Fatal(err)
	}
	pending(t, database, knowledge.Remove, 1, 0)
	take(t, database, knowledge.Remove, false)
}
