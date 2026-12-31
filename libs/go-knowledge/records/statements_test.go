// Tests of statements: what is saved comes back, and what the deletion of a source leaves of them.

package records_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// secret returns a sealed value that nobody can open.
func secret(data string) keys.Sealed {
	return keys.Sealed{Key: "k09.data/main@1", Wrapped: []byte("wrapped"), Data: []byte(data)}
}

// say saves a statement that rests on passages of these objects, and returns it. Everything that it can
// have is set, apart from a review.
func say(t *testing.T, database *records.Database, objects ...wire.ID) knowledge.Statement {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Millisecond)
	made := knowledge.Statement{
		ID: wire.NewID(), Area: area, Space: "handbook", Status: knowledge.Proposal, Generated: true, Author: reader,
		Owners: []wire.Pseudonym{reader}, Scope: []string{"staff"}, Language: "en", ValidFrom: now,
		ValidUntil: now.Add(time.Hour), Text: secret("text"), Hash: wire.SHA256([]byte("text")), Created: now,
		Relations: []knowledge.Relation{{Kind: knowledge.Supports, Statement: wire.NewID()}}, Evidence: proof(11),
	}
	for _, object := range objects {
		made.Sources = append(made.Sources, knowledge.Support{Passage: wire.NewID(), Object: object, Revision: 1})
	}
	if err := database.SaveStatements(t.Context(), made); err != nil {
		t.Fatal(err)
	}
	return made
}

// told returns a statement as the database has it, with its times in UTC.
func told(t *testing.T, database *records.Database, id wire.ID) knowledge.Statement {
	t.Helper()
	found, err := database.Statements(t.Context(), []wire.ID{id, wire.NewID()})
	if err != nil || len(found) != 1 {
		t.Fatalf("statements %+v, %v", found, err)
	}
	statement := found[id]
	statement.Created = statement.Created.UTC()
	statement.ValidFrom, statement.ValidUntil = statement.ValidFrom.UTC(), statement.ValidUntil.UTC()
	if statement.Review != nil {
		statement.Review.At = statement.Review.At.UTC()
	}
	return statement
}

// spaced returns a database with a source, a knowledge space, and two items.
func spaced(t *testing.T) (database *records.Database, first, second wire.ID) {
	t.Helper()
	database, wiki := known(t)
	space := knowledge.Space{ID: "handbook", Area: area, Name: "Handbook", DataClass: "internal", Evidence: proof(2)}
	if err := database.SaveSpace(t.Context(), space); err != nil {
		t.Fatal(err)
	}
	first = save(t, database, wiki, "a", wire.SHA256([]byte("a"))).object.ID
	return database, first, save(t, database, wiki, "b", wire.SHA256([]byte("b"))).object.ID
}

func TestAStatementComesBackAsItWasSaved(t *testing.T) {
	database, first, second := spaced(t)
	saved := say(t, database, second, first, second)
	if found := told(t, database, saved.ID); !reflect.DeepEqual(found, saved) {
		t.Errorf("statement %+v, saved %+v", found, saved)
	}
	made, err := database.Derivatives(t.Context(), second)
	if err != nil || len(made) != 1 || made[0].ID != saved.ID || made[0].Kind != knowledge.KnowledgeStatement ||
		made[0].Generator != "generated" || len(made[0].Inputs) != 2 {
		t.Errorf("derivatives %+v, %v", made, err)
	}

	changed := saved
	changed.Status, changed.Evidence = knowledge.Rejected, proof(12)
	changed.Review = &knowledge.Review{By: "p-2", At: saved.ValidUntil, Justification: secret("wrong")}
	other := changed
	// Nothing else of a statement ever changes.
	other.Text, other.Owners, other.Sources = secret("another"), []wire.Pseudonym{"p-3"}, saved.Sources[:1]
	if err := database.SaveStatements(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	if found := told(t, database, saved.ID); !reflect.DeepEqual(found, changed) {
		t.Errorf("statement %+v, changed %+v", found, changed)
	}
	if made, err = database.Derivatives(t.Context(), second); err != nil || len(made) > 0 {
		t.Errorf("a rejected statement is a valid derivative: %+v, %v", made, err)
	}
}

func TestAStatementWithoutLimitsHasNone(t *testing.T) {
	database, first, _ := spaced(t)
	plain := knowledge.Statement{
		ID: wire.NewID(), Area: area, Space: "handbook", Status: knowledge.Proposal, Author: reader,
		Owners: []wire.Pseudonym{reader}, Text: secret("text"), Created: time.Now(), Evidence: proof(11),
		Sources: []knowledge.Support{{Passage: wire.NewID(), Object: first, Revision: 1}},
	}
	if err := database.SaveStatements(t.Context(), plain); err != nil {
		t.Fatal(err)
	}
	found := told(t, database, plain.ID)
	if found.Scope != nil || !found.ValidFrom.IsZero() || !found.ValidUntil.IsZero() || found.Review != nil ||
		len(found.Relations) != 0 || found.Generated {
		t.Errorf("statement %+v", found)
	}
	plain.ID, plain.Space = wire.NewID(), "elsewhere"
	if err := database.SaveStatements(t.Context(), plain); err == nil {
		t.Error("a statement is in a space that does not exist")
	}
}

func TestWhatADeletionLeavesOfStatements(t *testing.T) {
	database, first, second := spaced(t)
	both, one, other := say(t, database, first, second), say(t, database, first), say(t, database, second)
	rejected := one
	rejected.Status = knowledge.Rejected
	if err := database.SaveStatements(t.Context(), rejected); err != nil {
		t.Fatal(err)
	}
	resting := func(object wire.ID, expected ...wire.ID) {
		t.Helper()
		found, err := database.RestingOn(t.Context(), []wire.ID{object, wire.NewID()})
		var ids []wire.ID
		for _, each := range found {
			ids = append(ids, each.ID)
		}
		slices.Sort(expected)
		if err != nil || !slices.Equal(ids, expected) {
			t.Errorf("on %s rest %v, %v, expected %v", object, ids, err, expected)
		}
	}
	resting(first, both.ID)
	resting(second, both.ID, other.ID)
	if err := remove(t.Context(), database, second, knowledge.DeletedInSource); err != nil {
		t.Fatal(err)
	}
	if found := told(t, database, other.ID); found.Erased() {
		t.Error("the text is gone although nothing was erased")
	}
	// What was erased can also be in the text of a statement that nobody uses any more.
	if err := remove(t.Context(), database, first, knowledge.Erasure); err != nil {
		t.Fatal(err)
	}
	for id, erased := range map[wire.ID]bool{both.ID: true, one.ID: true, other.ID: false} {
		if found := told(t, database, id); found.Erased() != erased {
			t.Errorf("statement %s without a text: %v", id, found.Erased())
		}
	}
	both.Status = knowledge.Invalid
	both.Review = &knowledge.Review{By: "p-2", At: both.Created, Justification: secret("right")}
	if err := database.SaveStatements(t.Context(), both); err != nil {
		t.Fatal(err)
	}
	found := told(t, database, both.ID)
	if found.Status != knowledge.Invalid || found.Review == nil || len(found.Review.Justification.Data) > 0 {
		t.Errorf("the statement has ended as %+v", found)
	}
}

func TestAStatementThatHasEndedLeavesTheIndexes(t *testing.T) {
	database, first, _ := spaced(t)
	busy, idle := say(t, database, first), say(t, database, first)
	for _, each := range []wire.ID{busy.ID, idle.ID} {
		if err := database.Order(t.Context(), knowledge.Publish, each, 1); err != nil {
			t.Fatal(err)
		}
	}
	// Only the two items that are still to be derived count.
	if waiting, err := database.Backlog(t.Context(), 10); err != nil || waiting != 2 {
		t.Errorf("%d pieces of work wait, %v", waiting, err)
	}
	if job := take(t, database, knowledge.Publish, true); job.Object != busy.ID || job.Revision != 1 {
		t.Errorf("the work is %+v", job)
	}
	if err := database.Withdraw(t.Context(), []wire.ID{busy.ID, idle.ID}); err != nil {
		t.Fatal(err)
	}
	pending(t, database, knowledge.Publish, 0, 0)
	pending(t, database, knowledge.Remove, 2, 0)
	if job := take(t, database, knowledge.Remove, true); job.Object != idle.ID {
		t.Errorf("the work is %+v", job)
	}
	take(t, database, knowledge.Remove, false)
}

func TestWhereSomethingCanBeLeft(t *testing.T) {
	database, first, _ := spaced(t)
	made := say(t, database, first)
	all := make([]knowledge.Partition, 2)
	for index, each := range []wire.Area{"another", area} {
		var err error
		if all[index], err = database.Begin(t.Context(), each); err != nil {
			t.Fatal(err)
		}
	}
	for id, expected := range map[wire.ID][]knowledge.Partition{first: all[1:], made.ID: all[1:], wire.NewID(): all} {
		if left, err := database.Remains(t.Context(), id); err != nil || !slices.Equal(left.Partitions, expected) {
			t.Errorf("of %s something can be in %+v, %v", id, left.Partitions, err)
		}
	}
}

func TestTheClassOfAnObjectSurvivesItsDeletion(t *testing.T) {
	database, wiki := known(t)
	outside := true
	object := save(t, database, wiki, item, wire.SHA256([]byte("content"))).object.ID
	expected := map[wire.ID]knowledge.Mark{object: {Source: wiki, Label: "General", Origin: knowledge.Origin{
		Container: "sites/7", MediaType: "text/plain", ExternalAuthor: &outside,
	}}}
	for _, step := range []string{"before", "after"} {
		found, err := database.Marks(t.Context(), []wire.ID{object, wire.NewID()})
		if err != nil || !reflect.DeepEqual(found, expected) {
			t.Errorf("%s the deletion: %+v, %v", step, found, err)
		}
		if step == "before" {
			if err := remove(t.Context(), database, object, knowledge.Erasure); err != nil {
				t.Fatal(err)
			}
			left := expected[object]
			left.Origin.Container = ""
			expected[object] = left
		}
	}
}

func TestStatementsAreListedFromTheNewest(t *testing.T) {
	database, first, second := spaced(t)
	made := []wire.ID{}
	for range 4 {
		made = append(made, say(t, database, second).ID)
	}
	say(t, database, first)
	slices.Sort(made)
	slices.Reverse(made)
	rejected := told(t, database, made[2])
	rejected.Status = knowledge.Rejected
	err := errors.Join(database.SaveStatements(t.Context(), rejected),
		remove(t.Context(), database, first, knowledge.Erasure))
	if err != nil {
		t.Fatal(err)
	}
	all := knowledge.Selection{Area: area, Spaces: []string{"handbook", "team"}, Limit: 9}
	change := func(change func(wanted *knowledge.Selection)) knowledge.Selection {
		wanted := all
		change(&wanted)
		return wanted
	}
	for name, each := range map[string]struct {
		wanted   knowledge.Selection
		expected []wire.ID
	}{
		"all with a text":  {all, made},
		"the first two":    {change(func(w *knowledge.Selection) { w.Limit = 2 }), made[:2]},
		"those before":     {change(func(w *knowledge.Selection) { w.Before = made[1] }), made[2:]},
		"none before":      {change(func(w *knowledge.Selection) { w.Before = made[3] }), nil},
		"with a status":    {change(func(w *knowledge.Selection) { w.Status = knowledge.Rejected }), made[2:3]},
		"of another space": {change(func(w *knowledge.Selection) { w.Spaces = []string{"team"} }), nil},
		"of another area":  {change(func(w *knowledge.Selection) { w.Area = "another" }), nil},
	} {
		found, err := database.NewestStatements(t.Context(), each.wanted)
		if err != nil || !slices.Equal(found, each.expected) {
			t.Errorf("%s: %v, %v, expected %v", name, found, err, each.expected)
		}
	}
}

func TestOnlyWhatIsLeftIsHeld(t *testing.T) {
	database, first, second := spaced(t)
	if err := remove(t.Context(), database, first, knowledge.DeletedInSource); err != nil {
		t.Fatal(err)
	}
	made := say(t, database, second)
	err := database.Write(t.Context(), func(ctx context.Context) error {
		items, err := database.HoldItems(ctx, []wire.ID{second, first})
		if err != nil {
			return err
		}
		if _, there := items[second]; !there || len(items) != 1 {
			t.Errorf("held are %+v", items)
		}
		statements, err := database.HoldStatements(ctx, []wire.ID{made.ID, wire.NewID()})
		if len(statements) != 1 || statements[made.ID].Space != "handbook" {
			t.Errorf("held are %+v", statements)
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
}
