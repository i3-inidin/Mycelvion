// Tests of sealed originals in a real S3-compatible store: they come back, nobody can exchange them, and
// the store learns nothing.

package originals_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/originals"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

var described = knowledge.Description{Title: "Travel rules", Link: "https://files.example.org/travel"}

func TestMain(m *testing.M) { os.Exit(knowledgetest.Main(m)) }

// stage is a keeper with its store and its key service.
type stage struct {
	*originals.Keeper
	store  *originals.Store
	kernel *trusttest.Kernel
}

// open returns a stage with a store of the given settings.
func open(t *testing.T, kernel *trusttest.Kernel, settings map[string]string) stage {
	t.Helper()
	var store *originals.Store
	_, err := unittest.Run(t, kernel.Installation, "k09-ingest", settings,
		func(_ context.Context, base *unit.Base) error {
			store = originals.Open(base)
			return base.Settings.Err()
		})
	if err != nil {
		t.Fatal(err)
	}
	catalogue := servicetest.Catalogue(t, "k09")
	service := keys.NewService(kernel.Client("k09-ingest", keys.Provider(kernel.Vault.Address), nil), catalogue)
	return stage{originals.NewKeeper(service, store, catalogue), store, kernel}
}

// kept returns a revision whose content is in the store.
func (s stage) kept(t *testing.T, content []byte) *knowledge.Revision {
	t.Helper()
	revision := &knowledge.Revision{Object: wire.NewID(), Number: 1}
	if err := s.Keep(servicetest.Run(t), "sales", revision, content, described); err != nil {
		t.Fatal(err)
	}
	return revision
}

// expect checks the code of a problem.
func expect(t *testing.T, err error, code string) {
	t.Helper()
	if found, isProblem := problem.As(err); !isProblem || found.Code != code {
		t.Errorf("expected %s, got %v", code, err)
	}
}

func TestAnOriginalComesBack(t *testing.T) {
	kernel := trusttest.New(t)
	stage, ctx := open(t, kernel, knowledgetest.StartOriginals(t, kernel.Installation)), servicetest.Run(t)
	large := make([]byte, 8<<20)
	_, _ = rand.Read(large)
	for name, content := range map[string][]byte{"text": []byte("Trips are free."), "empty": {}, "large": large} {
		revision := stage.kept(t, content)
		if found, err := stage.Content(ctx, revision); err != nil || !bytes.Equal(found, content) {
			t.Errorf("%s: %d bytes, %v", name, len(found), err)
		}
		if found, err := stage.Description(ctx, revision); err != nil || found != described {
			t.Errorf("%s: description %+v, %v", name, found, err)
		}
	}
}

func TestTheStoreLearnsNothing(t *testing.T) {
	kernel := trusttest.New(t)
	stage, ctx := open(t, kernel, knowledgetest.StartOriginals(t, kernel.Installation)), servicetest.Run(t)
	content := []byte("Trips are booked early.")
	revision := stage.kept(t, content)
	stored, err := stage.store.Get(ctx, revision.Place)
	if err != nil || bytes.Contains(stored, content[:8]) || bytes.Contains(revision.Description, []byte("Travel")) {
		t.Errorf("content or title can be read: %v", err)
	}
	if hash := strings.TrimPrefix(string(wire.SHA256(content)), "sha256:"); strings.Contains(revision.Place, hash) {
		t.Error("the name in the store shows what the content is")
	}
	name := strings.TrimPrefix(string(wire.SHA256(stored)), "sha256:")
	if revision.Place != "sales/"+string(revision.Object)+"/"+name {
		t.Errorf("the name %s is not the hash of what is stored", revision.Place)
	}
}

func TestNobodyCanExchangeAnOriginal(t *testing.T) {
	kernel := trusttest.New(t)
	stage, ctx := open(t, kernel, knowledgetest.StartOriginals(t, kernel.Installation)), servicetest.Run(t)
	revision, other := stage.kept(t, []byte("Trips are booked early.")), stage.kept(t, []byte("Trips are free."))
	foreign, err := stage.store.Get(ctx, other.Place)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{"another original": foreign, "anything": []byte("Trips are free.")} {
		if err := stage.store.Put(ctx, revision.Place, content); err != nil {
			t.Fatal(err)
		}
		_, err := stage.Content(ctx, revision)
		t.Log(name)
		expect(t, err, "k09.internal.unexpected")
	}
	moved := *revision
	moved.Description = other.Description
	_, err = stage.Description(ctx, &moved)
	expect(t, err, "k09.internal.unexpected")
	moved = *other
	moved.Object = revision.Object
	if _, err = stage.Content(ctx, &moved); err == nil {
		t.Error("the key of one object opens another")
	}
}

func TestWhatIsRemovedIsGone(t *testing.T) {
	kernel := trusttest.New(t)
	stage, ctx := open(t, kernel, knowledgetest.StartOriginals(t, kernel.Installation)), servicetest.Run(t)
	revision := stage.kept(t, []byte("Trips are booked early."))
	for range 2 {
		if err := stage.Remove(ctx, revision.Place); err != nil {
			t.Fatal(err)
		}
	}
	_, err := stage.Content(ctx, revision)
	expect(t, err, "k09.unavailable.provider")
	revision.Wrapped = nil
	_, err = stage.Description(ctx, revision)
	expect(t, err, "k09.internal.unexpected")
}

func TestADescriptionCanChange(t *testing.T) {
	kernel := trusttest.New(t)
	stage, ctx := open(t, kernel, knowledgetest.StartOriginals(t, kernel.Installation)), servicetest.Run(t)
	revision, renamed := stage.kept(t, []byte("Trips are booked early.")), knowledge.Description{Title: "Trips"}
	if err := stage.Describe(ctx, revision, renamed); err != nil {
		t.Fatal(err)
	}
	if found, err := stage.Description(ctx, revision); err != nil || found != renamed {
		t.Errorf("description %+v, %v", found, err)
	}
}

func TestNothingIsKeptWithoutStoreOrKeys(t *testing.T) {
	kernel := trusttest.New(t)
	settings := knowledgetest.StartOriginals(t, kernel.Installation)
	stage, ctx := open(t, kernel, settings), servicetest.Run(t)
	revision := &knowledge.Revision{Object: wire.NewID(), Number: 1}
	keep := func(by *originals.Keeper) error { return by.Keep(ctx, "sales", revision, []byte("text"), described) }
	knowledgetest.Outage(t, knowledgetest.Originals, func() {
		expect(t, keep(stage.Keeper), "k09.unavailable.provider")
	})
	if err := keep(stage.Keeper); err != nil {
		t.Errorf("after the outage: %v", err)
	}
	expect(t, keep(open(t, kernel, nil).Keeper), "k09.unavailable.provider")
	unknown := filepath.Join(t.TempDir(), "unknown")
	if err := os.WriteFile(unknown, []byte(strings.Repeat("1", 64)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	own := maps.Clone(settings)
	own["ORIGINALS_ACCESS_ID"], own["ORIGINALS_ACCESS_FILE"] = "GK"+strings.Repeat("1", 32), unknown
	expect(t, keep(open(t, kernel, own).Keeper), "k09.unavailable.provider")
	kernel.Vault.Fail("halted.provider")
	expect(t, keep(stage.Keeper), "k09.halted.keys")
}
