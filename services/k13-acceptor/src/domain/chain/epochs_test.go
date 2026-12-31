// The chain after restores that have lost entries (K13 LLD 6.1). The first entry of an epoch is made by hand here.

package chain_test

import (
	"errors"
	"maps"
	"testing"
	"testing/synctest"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
)

// says changes the first entry of an epoch and what its fields say.
type says func(first *entry.Entry, fields map[string]any)

// truth leaves the first entry as it is.
func truth(*entry.Entry, map[string]any) {}

// restored ends the epoch of a state with as many entries as are left, and returns the state of the next one,
// which has nothing but its first entry in the log.
func (s *state) restored(t *testing.T, left int, change says) *state {
	t.Helper()
	next, lost := newState(1), len(s.log)-1
	next.epoch, next.people, next.past = s.epoch+1, s.people, map[uint64]*state{s.epoch: s}
	maps.Copy(next.past, s.past)
	s.log = s.log[:left]
	fields := map[string]any{
		"epoch": next.epoch, "reason": "backup_restore", "lost_from": left, "lost_to": lost,
		"restored_size": left, "restored_root": rootOf(s.log),
	}
	first := entry.Entry{
		Type: chain.Beginning, Version: 3, Time: wire.Now(), Source: "spiffe://test/k13",
		Run: "0193c1a2-0000-7000-8000-000000000001", Purpose: "system.checkpoint", Previous: entry.Empty,
	}
	change(&first, fields)
	said, err := wire.Canonical(fields)
	if err != nil {
		t.Fatal(err)
	}
	first.Fields = said
	content, err := first.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	next.log = [][]byte{content}
	return next
}

// three returns a state with an entry for each of the keys 1, 2 and 3, and their places.
func three(t *testing.T) (*state, []chain.Place) {
	t.Helper()
	over := newState(1)
	running, stop := start(t, over)
	defer stop()
	return over, write(t, running, drafts("1", "2", "3")...)
}

func TestWhatIsLeftOfAnEpochStaysReadable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over, places := three(t)
		running, stop := start(t, over.restored(t, 2, truth))
		defer stop()
		for _, place := range places[:2] {
			if found, err := running.Entry(t.Context(), 1, place.Sequence); err != nil || found.Leaf != place.Leaf {
				t.Errorf("entry %+v, %v", found, err)
			}
		}
		for number, expected := range map[uint64]int{1: 2, 2: 1} {
			found, more, err := running.Search(t.Context(), number, chain.Query{Limit: 10})
			if err != nil || len(found) != expected || more {
				t.Errorf("%d entries in epoch %d, %v", len(found), number, err)
			}
		}
		if _, err := running.Inclusion(t.Context(), 1, 0, 2); err != nil {
			t.Error(err)
		}
		if _, err := running.Consistency(t.Context(), 1, 1, 2); err != nil {
			t.Error(err)
		}
		if size, _, err := running.Tree(t.Context()); err != nil || size != 1 || running.Epoch() != 2 {
			t.Errorf("epoch %d with %d entries, %v", running.Epoch(), size, err)
		}
	})
}

func TestNobodyFindsWhatIsLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over, _ := three(t)
		running, stop := start(t, over.restored(t, 2, truth))
		defer stop()
		for name, ask := range map[string]func() error{
			"entry":            func() error { _, err := running.Entry(t.Context(), 1, 2); return err },
			"proof with it":    func() error { _, err := running.Inclusion(t.Context(), 1, 0, 3); return err },
			"growth to it":     func() error { _, err := running.Consistency(t.Context(), 1, 2, 3); return err },
			"before the first": func() error { _, err := running.Entry(t.Context(), 0, 0); return err },
			"a later epoch":    func() error { _, err := running.Entry(t.Context(), 3, 0); return err },
			"search in it": func() error {
				_, _, err := running.Search(t.Context(), 3, chain.Query{Limit: 1})
				return err
			},
		} {
			if err := ask(); !errors.Is(err, chain.ErrNotFound) {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
}

// Those who have written an entry before the restore write it again when they got no answer.
func TestAKeyKeepsItsPlaceUnlessItsEntryIsLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over, places := three(t)
		running, stop := start(t, over.restored(t, 2, truth))
		defer stop()
		again := write(t, running, drafts("1", "3", "2")...)
		if again[0] != places[0] || again[2] != places[1] {
			t.Errorf("places %v, before the restore %v", again, places)
		}
		if again[1].Sequence != 1 || again[1].Leaf == places[2].Leaf {
			t.Errorf("the lost entry is at %v, before the restore at %v", again[1], places[2])
		}
		if repeated := write(t, running, drafts("3")...); repeated[0] != again[1] {
			t.Errorf("repeated at %v instead of %v", repeated[0], again[1])
		}
		other := []intake.Draft{draft("1", "other")}
		if _, err := running.Write(t.Context(), other); !errors.Is(err, chain.ErrConflict) {
			t.Errorf("other content under a key of the epoch before: %v", err)
		}
	})
}

func TestALostIndexIsRebuiltForEveryEpoch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over, _ := three(t)
		next := over.restored(t, 2, truth)
		over.leaves, over.keys, over.contents = nil, map[chain.Key]uint64{}, map[uint64][]byte{}
		running, stop := start(t, next)
		defer stop()
		found, _, err := running.Search(t.Context(), 1, chain.Query{Limit: 10})
		if err != nil || len(found) != 2 {
			t.Errorf("%d entries, %v", len(found), err)
		}
		if err := errors.Join(over.broken(), next.broken()); err != nil {
			t.Error(err)
		}
	})
}

// The first epoch can lose all of its entries, and the next restore can lose some of those that came after them.
func TestEveryRestoreWithALossBeginsAnEpoch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first, _ := three(t)
		second := first.restored(t, 0, truth)
		running, stop := start(t, second)
		places := write(t, running, drafts("4", "5", "6")...)
		stop()
		third := second.restored(t, 2, truth) // its beginning and the entry of 4
		running, stop = start(t, third)
		for number, expected := range map[uint64]int{1: 0, 2: 2, 3: 1} {
			found, _, err := running.Search(t.Context(), number, chain.Query{Limit: 10})
			if err != nil || len(found) != expected {
				t.Errorf("%d entries in epoch %d, %v", len(found), number, err)
			}
		}
		again := write(t, running, drafts("1", "4", "5")...)
		if again[0].Sequence != 1 || again[1] != places[0] || again[2].Sequence != 2 {
			t.Errorf("places %v, before the restore %v", again, places)
		}
		stop()
		third.answers(chain.Signed{Epoch: 1, Size: 3, Root: rootOf(third.log)}, nil)
		running, stop = start(t, third)
		defer stop()
		if reason := halted(t, running); reason != chain.Consistency {
			t.Errorf("reason %s, although nobody has signed the epoch between", reason)
		}
	})
}
