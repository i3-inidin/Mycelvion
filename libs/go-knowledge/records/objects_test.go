// Tests of the metadata of items: what is saved comes back, and what a deletion leaves.

package records_test

import (
	"cmp"
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	item   = "sites/7/Travel rules.docx"
	reader = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
)

// saved is an object with a revision and rights in the database.
type saved struct {
	object   knowledge.Object
	revision knowledge.Revision
	rights   knowledge.Rights
}

// save puts an item of a new source, or of a given one, into the database.
func save(t *testing.T, database *records.Database, from wire.ID, name string, content wire.Hash) saved {
	t.Helper()
	outside := true
	made := saved{object: knowledge.Object{
		ID: wire.NewID(), Source: from, Area: area, Name: name, Container: "sites/7", Label: "General",
		ExternalAuthor: &outside, Revision: 1, Rights: 1, Described: wire.SHA256([]byte("title")),
		Confirmed: wire.Now().Time, Evidence: proof(4),
	}}
	made.revision = knowledge.Revision{
		Object: made.object.ID, Number: 1, Content: content, Size: 11, MediaType: "text/plain", Language: "en",
		SourceVersion: `"7"`, Modified: wire.Now().Time, Place: "sales/somewhere", Key: "k09.data/main@1",
		Wrapped: []byte("wrapped"), Description: []byte("sealed"), Evidence: proof(4),
	}
	made.rights = knowledge.NewRights([]string{"staff"}, []wire.Pseudonym{reader}, reader)
	made.rights.Version, made.rights.Evidence = 1, proof(5)
	err := database.Write(t.Context(), func(ctx context.Context) error {
		if err := database.SaveObject(ctx, made.object); err != nil {
			return err
		}
		if err := database.SaveRevision(ctx, made.revision); err != nil {
			return err
		}
		if err := database.SaveRights(ctx, made.object.ID, made.rights); err != nil {
			return err
		}
		return database.Order(ctx, knowledge.Derive, made.object.ID, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// check compares everything the database has of an object.
func check(t *testing.T, database *records.Database, wanted saved) {
	t.Helper()
	ctx, id := t.Context(), wanted.object.ID
	object, err := database.Object(ctx, wanted.object.Source, wanted.object.Name)
	if err != nil || object == nil {
		t.Fatalf("no object: %v", err)
	}
	object.Confirmed = object.Confirmed.UTC()
	if !reflect.DeepEqual(*object, wanted.object) {
		t.Errorf("object %+v, saved %+v", *object, wanted.object)
	}
	revision, err := database.Revision(ctx, id, wanted.revision.Number)
	if err != nil || revision == nil {
		t.Fatalf("no revision: %v", err)
	}
	revision.Modified = revision.Modified.UTC()
	if !reflect.DeepEqual(*revision, wanted.revision) {
		t.Errorf("revision %+v, saved %+v", *revision, wanted.revision)
	}
	rights, err := database.Rights(ctx, id, wanted.rights.Version)
	if err != nil || rights == nil || !reflect.DeepEqual(*rights, wanted.rights) {
		t.Errorf("rights %+v, saved %+v, %v", rights, wanted.rights, err)
	}
}

// known returns a database with a source.
func known(t *testing.T) (*records.Database, wire.ID) {
	t.Helper()
	database, wiki := database(t), source("wiki")
	if err := database.SaveSource(t.Context(), wiki); err != nil {
		t.Fatal(err)
	}
	return database, wiki.ID
}

func TestAnItemComesBackAsItWasSaved(t *testing.T) {
	database, wiki := known(t)
	made := save(t, database, wiki, item, wire.SHA256([]byte("content")))
	check(t, database, made)

	made.object.ExternalAuthor, made.object.Container, made.object.Label = nil, "sites/8", ""
	made.object.Rights, made.object.Evidence = 2, proof(6)
	made.revision.Description, made.revision.Language, made.revision.Evidence = []byte("other"), "", proof(6)
	made.rights = knowledge.NewRights(nil, nil, "")
	made.rights.Version, made.rights.Stale, made.rights.Evidence = 2, true, proof(7)
	other := made.revision
	other.Content, other.Place = wire.SHA256([]byte("something else")), "elsewhere"
	if err := database.SaveObject(t.Context(), made.object); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveRevision(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveRights(t.Context(), made.object.ID, made.rights); err != nil {
		t.Fatal(err)
	}
	// The content of a revision and the place of its original did not change.
	check(t, database, made)
	if err := database.SaveRights(t.Context(), made.object.ID, made.rights); err == nil {
		t.Error("a version of the rights was overwritten")
	}
	if found, err := database.Object(t.Context(), wire.NewID(), item); err != nil || found != nil {
		t.Errorf("the item is in another source: %+v, %v", found, err)
	}
}

func TestAConnectorSeesWhatK09Has(t *testing.T) {
	database, wiki := known(t)
	files := source("files")
	if err := database.SaveSource(t.Context(), files); err != nil {
		t.Fatal(err)
	}
	var expected []knowledge.Held
	for _, name := range []string{"c", "a", "b", "gone"} {
		made := save(t, database, wiki, name, wire.SHA256([]byte(name)))
		expected = append(expected, knowledge.Held{Object: made.object.ID, Name: name, SourceVersion: `"7"`})
	}
	save(t, database, files.ID, "d", wire.SHA256([]byte("d")))
	if err := remove(t.Context(), database, expected[3].Object, knowledge.DeletedInSource); err != nil {
		t.Fatal(err)
	}
	expected = expected[:3]
	slices.SortFunc(expected, func(one, other knowledge.Held) int { return cmp.Compare(one.Object, other.Object) })
	var found []knowledge.Held
	for after := wire.ID(""); ; after = found[len(found)-1].Object {
		page, err := database.Held(t.Context(), wiki, after, 2)
		if err != nil {
			t.Fatal(err)
		}
		if found = append(found, page...); len(page) < 2 {
			break
		}
	}
	if !slices.Equal(found, expected) {
		t.Errorf("found %+v instead of %+v", found, expected)
	}
}

// remove deletes an object with the next number.
func remove(ctx context.Context, database *records.Database, object wire.ID, reason knowledge.Reason) error {
	return database.Write(ctx, func(ctx context.Context) error {
		last, err := database.LastDeletion(ctx)
		if err != nil {
			return err
		}
		return database.Delete(ctx, knowledge.Deletion{
			Sequence: last + 1, Object: object, Reason: reason, Time: time.Now(), Evidence: proof(9),
		})
	})
}

// checkDeleted checks that nothing personal is left of the only object, and that its removal waits.
func checkDeleted(t *testing.T, database *records.Database, was saved) {
	t.Helper()
	ctx := t.Context()
	if found, err := database.Object(ctx, was.object.Source, was.object.Name); err != nil || found != nil {
		t.Errorf("the object is still there: %+v, %v", found, err)
	}
	left, err := database.Revision(ctx, was.object.ID, 1)
	if err != nil || left.Content != was.revision.Content {
		t.Errorf("revision %+v, %v", left, err)
	} else if len(left.Key)+len(left.Wrapped)+len(left.Description) != 0 {
		t.Errorf("the revision can still be opened: %+v", left)
	}
	if rights, err := database.Rights(ctx, was.object.ID, 1); err != nil || rights != nil {
		t.Errorf("readers are left: %+v, %v", rights, err)
	}
	var names int
	var work []string
	err = database.Store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(name) + count(nullif(container, '')),
  (SELECT array_agg(kind) FROM job) FROM object`).Scan(&names, &work)
	})
	if err != nil || names != 0 || !slices.Equal(work, []string{"remove"}) {
		t.Errorf("%d names, work %v, %v", names, work, err)
	}
}

func TestWhatADeletionLeaves(t *testing.T) {
	database, wiki := known(t)
	ctx, content := t.Context(), wire.SHA256([]byte("content"))
	made := save(t, database, wiki, item, content)
	if err := remove(ctx, database, made.object.ID, knowledge.DeletedInSource); err != nil {
		t.Fatal(err)
	}
	checkDeleted(t, database, made)
	if err := remove(ctx, database, made.object.ID, knowledge.Erasure); err == nil {
		t.Error("an object is deleted twice")
	}
	deletion, err := database.DeletionOf(ctx, wiki, item)
	if err != nil || deletion.Sequence != 1 || deletion.Object != made.object.ID || deletion.Evidence != proof(9) {
		t.Errorf("deletion %+v, %v", deletion, err)
	}
	again := save(t, database, wiki, item, content)
	check(t, database, again)
}

func TestOnlyErasedContentIsRefused(t *testing.T) {
	database, wiki := known(t)
	ctx, content := t.Context(), wire.SHA256([]byte("content"))
	was := func(name string, content wire.Hash) bool {
		t.Helper()
		found, err := database.Erased(ctx, wiki, name, content)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	for _, reason := range []knowledge.Reason{knowledge.DeletedInSource, knowledge.Erasure} {
		if was(item, content) {
			t.Errorf("erased before the deletion with %s", reason)
		}
		if err := remove(ctx, database, save(t, database, wiki, item, content).object.ID, reason); err != nil {
			t.Fatal(err)
		}
	}
	if !was(item, content) || was(item, wire.SHA256([]byte("other"))) || was("other", content) {
		t.Error("not exactly the erased content of the item is known")
	}
	if last, err := database.LastDeletion(ctx); err != nil || last != 2 {
		t.Errorf("last deletion %d, %v", last, err)
	}
}

func TestWorkWaits(t *testing.T) {
	database, wiki := known(t)
	for _, name := range []string{"a", "b", "c"} {
		made := save(t, database, wiki, name, wire.SHA256([]byte(name)))
		if err := database.Order(t.Context(), knowledge.Derive, made.object.ID, 1); err != nil {
			t.Fatal(err)
		}
	}
	for bound, expected := range map[int]int{2: 2, 10: 3} {
		if waiting, err := database.Backlog(t.Context(), bound); err != nil || waiting != expected {
			t.Errorf("%d of at most %d, %v", waiting, bound, err)
		}
	}
}

func TestOnlyOneChangeHoldsAnItem(t *testing.T) {
	database, wiki := known(t)
	hold := func(wait time.Duration, name string) error {
		ctx, cancel := context.WithTimeout(t.Context(), wait)
		defer cancel()
		return database.Write(ctx, func(ctx context.Context) error { return database.Hold(ctx, wiki, name) })
	}
	err := database.Write(t.Context(), func(ctx context.Context) error {
		if err := database.Hold(ctx, wiki, "a"); err != nil {
			return err
		}
		if hold(300*time.Millisecond, "a") == nil {
			t.Error("two changes hold the same item")
		}
		return hold(10*time.Second, "b")
	})
	if err != nil {
		t.Error(err)
	}
}
