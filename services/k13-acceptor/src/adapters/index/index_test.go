package index

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

const source = "spiffe://test/k05"

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// open returns the index of an epoch in an empty database.
func open(t *testing.T, epoch int) *Index {
	t.Helper()
	migrations, err := fs.Sub(files, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	return &Index{storetest.Open(t, servicetest.New(t), migrations), epoch}
}

// placed returns entries with keys for places from first on.
func placed(first uint64, keys ...string) []chain.Placed {
	made := make([]chain.Placed, 0, len(keys))
	place := first
	for _, key := range keys {
		stored := entry.Entry{
			Type: "f.question", Version: 1, Time: wire.Now(), Source: source,
			Run: "0193c1a2-0000-7000-8000-000000000000", Purpose: "answer", Fields: jsontext.Value(`{}`),
		}
		content := fmt.Appendf(nil, "content of %d", place)
		made = append(made, chain.Placed{
			Sequence: place, Leaf: entry.Leaf(content), Key: key, Entry: stored, Content: content,
		})
		place++
	}
	return made
}

// size returns the number of entries.
func size(t *testing.T, of *Index) uint64 {
	t.Helper()
	found, err := of.Size(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestARoundIsRecordedWithItsContent(t *testing.T) {
	index := open(t, 1)
	if found := size(t, index); found != 0 {
		t.Fatalf("an empty index has %d entries", found)
	}
	first, second := placed(0, "a", "b", "c"), placed(3, "d", "e")
	second[0].Entry.Area, second[0].Entry.Principal = "sales", "p-00000000000000000000000001"
	for _, round := range [][]chain.Placed{first, second} {
		if err := index.Reserve(t.Context(), round); err != nil {
			t.Fatal(err)
		}
	}
	if found := size(t, index); found != 5 {
		t.Errorf("%d entries", found)
	}
	contents, err := index.Contents(t.Context(), 0)
	if err != nil || len(contents) != 2 || string(contents[0]) != "content of 3" {
		t.Errorf("the content of the last round is %q, %v", contents, err)
	}
	found, err := index.Find(t.Context(), []chain.Key{{Source: source, Key: "b"}, {Source: source, Key: "e"},
		{Source: "spiffe://test/k09", Key: "a"}, {Source: source, Key: "unused"}})
	if err != nil || len(found) != 2 || found[chain.Key{Source: source, Key: "e"}] != 4 {
		t.Errorf("found %v, %v", found, err)
	}
	if leaf, err := index.Leaf(t.Context(), 4); err != nil || leaf != second[1].Leaf {
		t.Errorf("leaf %s, %v", leaf, err)
	}
}

func TestARoundIsRecordedAsAWhole(t *testing.T) {
	index := open(t, 1)
	if err := index.Reserve(t.Context(), placed(0, "a")); err != nil {
		t.Fatal(err)
	}
	if err := index.Reserve(t.Context(), placed(1, "b", "a")); err == nil {
		t.Error("a key was recorded twice")
	}
	if found := size(t, index); found != 1 {
		t.Errorf("%d entries", found)
	}
	if contents, err := index.Contents(t.Context(), 0); err != nil || len(contents) != 1 {
		t.Errorf("the content of the round before is gone: %q, %v", contents, err)
	}
}

func TestRestoredEntriesHaveNoKeys(t *testing.T) {
	index := open(t, 1)
	lost := placed(0, "", "")
	if err := index.Restore(t.Context(), lost); err != nil {
		t.Fatal(err)
	}
	if err := index.Restore(t.Context(), placed(2, "")); err != nil {
		t.Fatal(err)
	}
	if found := size(t, index); found != 3 {
		t.Errorf("%d entries", found)
	}
	if contents, err := index.Contents(t.Context(), 0); err != nil || len(contents) != 0 {
		t.Errorf("content %q, %v", contents, err)
	}
}

func TestAMissingEntryIsAContradiction(t *testing.T) {
	if _, err := open(t, 1).Leaf(t.Context(), 7); !errors.Is(err, chain.ErrContradiction) {
		t.Errorf("error %v", err)
	}
}

func TestTheProbeNoticesAnOutage(t *testing.T) {
	index := open(t, 1)
	for range 2 {
		if err := index.Probe(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	storetest.Outage(t, func() {
		if err := index.Probe(t.Context()); err == nil {
			t.Error("the probe wrote to a database that is stopped")
		}
	})
	var err error
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if err = index.Probe(t.Context()); err == nil {
			return
		}
	}
	t.Errorf("after the outage: %v", err)
}
