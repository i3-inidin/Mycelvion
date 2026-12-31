// Tests that a database with rows gets the schema of this version.

package postgres_test

import (
	"io/fs"
	"os"
	"testing"
	"testing/fstest"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

// before returns the migrations that come before one of them.
func before(t *testing.T, name string) fs.FS {
	t.Helper()
	all := os.DirFS("migrations")
	files, err := fs.ReadDir(all, ".")
	if err != nil {
		t.Fatal(err)
	}
	some := fstest.MapFS{}
	for _, file := range files {
		if file.Name() >= name {
			continue
		}
		content, err := fs.ReadFile(all, file.Name())
		if err != nil {
			t.Fatal(err)
		}
		some[file.Name()] = &fstest.MapFile{Data: content}
	}
	return some
}

// keep stores a change whose entry in the evidence chain has the number 7, like that of every other change here.
func keep(t *testing.T, kept *postgres.Switches, version int64, kind switches.Kind, entry string) error {
	t.Helper()
	return kept.Open(t.Context(), func(book switches.Book) error {
		return book.Keep(t.Context(), switches.Change{
			Entry:    switches.Entry{Feature: voice, Areas: []wire.Area{"works"}, Kind: kind, StateVersion: version},
			Evidence: wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte(entry))}, Time: wire.Now(),
		})
	})
}

// Numbers begin again in a new epoch of the evidence chain. The schema from before refuses a change with one that
// is taken. With this one it is stored, what was there stays, and no entry is taken over twice.
func TestADatabaseFromBeforeTakesChangesOfANewEpoch(t *testing.T) {
	installation := servicetest.New(t)
	settings := storetest.Settings(t, installation)
	opened, err := storetest.OpenWith(t, installation, settings, before(t, "0004"))
	if err != nil {
		t.Fatal(err)
	}
	kept := postgres.New(opened, &events{})
	if err := keep(t, kept, 1, switches.Activated, "an entry"); err != nil {
		t.Fatal(err)
	}
	if err := keep(t, kept, 2, switches.Deactivated, "an entry of the next epoch"); err == nil {
		t.Error("the schema from before takes a number twice, so this test shows nothing")
	}

	if opened, err = storetest.OpenWith(t, installation, settings, os.DirFS("migrations")); err != nil {
		t.Fatal(err)
	}
	kept = postgres.New(opened, &events{})
	if err := keep(t, kept, 2, switches.Deactivated, "an entry of the next epoch"); err != nil {
		t.Error(err)
	}
	if err := keep(t, kept, 3, switches.Activated, "an entry"); err == nil {
		t.Error("an entry is taken over twice")
	}
	found, err := kept.Records(t.Context(), []string{voice}, []wire.Area{"works"})
	if err != nil || len(found) != 2 || found[0].State != switches.Off || found[1].State != switches.On {
		t.Errorf("history %+v, %v", found, err)
	}
}
