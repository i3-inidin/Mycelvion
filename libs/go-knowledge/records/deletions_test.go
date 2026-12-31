// Tests of the deletion log: who reads it, and what several deletions of one change are.

package records_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// logged checks which deletions the log has after a number, by their numbers and objects.
func logged(t *testing.T, database *records.Database, after int64, limit int, expected map[int64]wire.ID) {
	t.Helper()
	found, err := database.Deletions(t.Context(), after, limit)
	if err != nil || len(found) != len(expected) {
		t.Fatalf("after %d: %+v, %v", after, found, err)
	}
	for index, each := range found {
		if each.Object != expected[each.Sequence] || index > 0 && each.Sequence <= found[index-1].Sequence {
			t.Errorf("after %d, place %d: %+v", after, index, each)
		}
	}
}

func TestTheLogNamesEveryDeletionWithItsStatements(t *testing.T) {
	database, wiki := known(t)
	ctx, objects := t.Context(), []wire.ID{}
	for _, name := range []string{"a", "b", "c", "d"} {
		objects = append(objects, save(t, database, wiki, name, wire.SHA256([]byte(name))).object.ID)
	}
	in, err := database.Begin(ctx, area)
	if err != nil {
		t.Fatal(err)
	}
	first, second := knowledge.Input{Object: objects[0], Revision: 1}, knowledge.Input{Object: objects[1], Revision: 1}
	statement := knowledge.Derivative{
		ID: wire.NewID(), Kind: knowledge.KnowledgeStatement, Partition: in, Generator: "person",
		Inputs: []knowledge.Input{first, second}, Complete: true, Evidence: proof(8),
	}
	if err := database.SaveText(ctx, in, first, &statement, nil); err != nil {
		t.Fatal(err)
	}
	if err := remove(ctx, database, objects[0], knowledge.DeletedInSource); err != nil {
		t.Fatal(err)
	}
	// Several objects go together, and each has its own number.
	at := time.Now()
	err = database.Delete(ctx, knowledge.Deletion{
		Sequence: 2, Object: objects[1], Reason: knowledge.Erasure, Request: wire.NewID(), Time: at, Evidence: proof(9),
	}, knowledge.Deletion{Sequence: 3, Object: objects[2], Reason: knowledge.Erasure, Time: at, Evidence: proof(10)})
	if err != nil {
		t.Fatal(err)
	}
	logged(t, database, 0, 10, map[int64]wire.ID{1: objects[0], 2: objects[1], 3: objects[2]})
	logged(t, database, 1, 1, map[int64]wire.ID{2: objects[1]})
	logged(t, database, 3, 10, nil)
	found, err := database.Deleted(ctx, objects)
	if err != nil || len(found) != 3 {
		t.Fatalf("deleted are %+v, %v", found, err)
	}
	for index, each := range found {
		if expected := index < 2; slices.Equal(each.Statements, []wire.ID{statement.ID}) != expected {
			t.Errorf("deletion %d names the statements %v", each.Sequence, each.Statements)
		}
	}
	areas, err := database.Areas(ctx, append(objects, wire.NewID()))
	if err != nil || len(areas) != 4 || areas[objects[0]] != area || areas[objects[3]] != area {
		t.Errorf("areas %v, %v", areas, err)
	}
}

// Whoever keeps something about a statement that was rejected or replaced learns from the log that its source is
// deleted later (K12 LLD 3.5).
func TestTheLogNamesStatementsThatHadEndedBefore(t *testing.T) {
	database, first, second := spaced(t)
	rejected, replaced, stands := say(t, database, first), say(t, database, first, second), say(t, database, first)
	rejected.Status, replaced.Status = knowledge.Rejected, knowledge.Invalid
	if err := database.SaveStatements(t.Context(), rejected, replaced); err != nil {
		t.Fatal(err)
	}
	if err := remove(t.Context(), database, first, knowledge.Erasure); err != nil {
		t.Fatal(err)
	}
	found, err := database.Deletions(t.Context(), 0, 10)
	if err != nil || len(found) != 1 {
		t.Fatalf("the log has %+v, %v", found, err)
	}
	named, expected := found[0].Statements, []wire.ID{rejected.ID, replaced.ID, stands.ID}
	slices.Sort(named)
	slices.Sort(expected)
	if !slices.Equal(named, expected) {
		t.Errorf("the deletion names the statements %v, not %v", named, expected)
	}
}

func TestSeveralDeletionsAreAllThereOrNone(t *testing.T) {
	database, wiki := known(t)
	made := save(t, database, wiki, item, wire.SHA256([]byte("content")))
	first := knowledge.Deletion{Sequence: 1, Object: made.object.ID, Reason: knowledge.Erasure, Evidence: proof(9)}
	twice := first
	twice.Sequence = 2
	if err := database.Delete(t.Context(), first, twice); err == nil {
		t.Error("an object is deleted twice")
	}
	check(t, database, made)
	logged(t, database, 0, 10, nil)
}

func TestTheLogKnowsWhatIsMissing(t *testing.T) {
	database, _ := known(t)
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	enter := func(number int) {
		t.Helper()
		err := database.Delete(t.Context(), knowledge.Deletion{
			Sequence: int64(number), Object: wire.NewID(), Reason: knowledge.DeletedInSource,
			Time: start.Add(time.Duration(number) * time.Hour), Evidence: proof(9),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	unbroken := func(expected time.Time, count int64) {
		t.Helper()
		until, missing, err := database.Unbroken(t.Context())
		if err != nil || !until.Equal(expected) || missing != count {
			t.Errorf("no number is missing until %v, then %d, %v", until, missing, err)
		}
	}
	unbroken(time.Unix(0, 0), 0)
	enter(3)
	enter(4)
	// Whether there were others before the first one, the log cannot know.
	unbroken(time.Unix(0, 0), 0)
	enter(1)
	unbroken(start.Add(time.Hour), 1)
	enter(2)
	unbroken(start.Add(4*time.Hour), 0)
}

// A unit that has brought back some deletions and then broken off begins at the same place again.
func TestAReplayKeepsItsStartUntilItEnds(t *testing.T) {
	database, _ := known(t)
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	begins := func(expected time.Time) {
		t.Helper()
		if since, err := database.BeginReplay(t.Context()); err != nil || !since.Equal(expected) {
			t.Errorf("the replay begins at %s instead of %s, %v", since, expected, err)
		}
	}
	for number := range 3 {
		err := database.Delete(t.Context(), knowledge.Deletion{
			Sequence: int64(number) + 1, Object: wire.NewID(), Reason: knowledge.DeletedInSource,
			Time: start.AddDate(0, 0, number), Evidence: proof(9),
		})
		if err != nil {
			t.Fatal(err)
		}
		begins(start)
	}
	if err := database.EndReplay(t.Context()); err != nil {
		t.Fatal(err)
	}
	begins(start.AddDate(0, 0, 2))
}

func TestReadersDoNotWaitForADeletion(t *testing.T) {
	database, _ := known(t)
	err := database.Write(t.Context(), func(ctx context.Context) error {
		if _, err := database.LastDeletion(ctx); err != nil {
			return err
		}
		soon, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		last, err := database.Watermark(soon)
		if last != 0 {
			t.Errorf("the last deletion is %d", last)
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
}
