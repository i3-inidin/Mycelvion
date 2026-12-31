// Tests that a database with rows gets the schema of this version.

package postgres_test

import (
	"io/fs"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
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

// proven returns a version whose entry in the evidence chain has the number 7, like that of every other one here.
func proven(number uint8, entry string) secrets.Version {
	made := version(number, time.Time{})
	made.Evidence = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte(entry))}
	return made
}

// Numbers begin again in a new epoch of the evidence chain. The schema from before refuses a version with one that
// is taken. With this one it is stored, what was there stays, and no entry proves two versions.
func TestADatabaseFromBeforeTakesVersionsOfANewEpoch(t *testing.T) {
	installation := servicetest.New(t)
	settings := storetest.Settings(t, installation)
	opened, err := storetest.OpenWith(t, installation, settings, before(t, "0002"))
	if err != nil {
		t.Fatal(err)
	}
	kept := postgres.New(opened, &events{})
	first, second := proven(1, "an entry"), proven(1, "an entry of the next epoch")
	keep(t, kept, models, first)
	if err := change(t, kept, mail, second); err == nil {
		t.Error("the schema from before takes a number twice, so this test shows nothing")
	}

	if opened, err = storetest.OpenWith(t, installation, settings, os.DirFS("migrations")); err != nil {
		t.Fatal(err)
	}
	kept = postgres.New(opened, &events{})
	if err := change(t, kept, mail, second); err != nil {
		t.Error(err)
	}
	if err := change(t, kept, secrets.Secret{Owner: "k11-adapter-files", Name: "share"}, first); err == nil {
		t.Error("an entry proves two versions")
	}
	expect(t, kept, models, first)
	expect(t, kept, mail, second)
}
