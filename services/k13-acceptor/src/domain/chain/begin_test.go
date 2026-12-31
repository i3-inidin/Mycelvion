// How a new epoch begins (K13 LLD 6.1): entries are lost, somebody permits it, and what is left is what was
// written.

package chain_test

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// permission lets an epoch begin within the next hour.
func permission(epoch uint64) chain.Permission {
	return chain.Permission{Epoch: epoch, Reason: "backup_restore", Until: time.Now().Add(time.Hour)}
}

// four returns a state with four entries, each from a round of its own, so that the index has the content of the
// last one only.
func four(t *testing.T) *state {
	t.Helper()
	over := newState(1)
	running, stop := start(t, over)
	defer stop()
	for _, key := range []string{"1", "2", "3", "4"} {
		write(t, running, draft(key, "a"))
	}
	return over
}

// signs adds checkpoints about the first entries of a state. The first ones of them have a time stamp.
func (s *state) signs(stamped int, sizes ...uint64) {
	for index, size := range sizes {
		s.signed.trees = append(s.signed.trees, signature{treeOf(s.log[:size]), index < stamped})
	}
}

// loses leaves the first entries of a state in its log, and the first rows in its index.
func (s *state) loses(left, indexed uint64) {
	s.log, s.leaves = s.log[:left], s.leaves[:indexed]
	for key, sequence := range s.keys {
		if sequence >= indexed {
			delete(s.keys, key)
			delete(s.contents, sequence)
		}
	}
}

// restore is what the first entry of an epoch says.
type restore struct {
	Epoch         uint64    `json:"epoch"`
	LostFrom      uint64    `json:"lost_from"`
	LostTo        uint64    `json:"lost_to"`
	Witnessed     uint64    `json:"last_witnessed_checkpoint"`
	WitnessedRoot wire.Hash `json:"last_witnessed_root"`
	Size          uint64    `json:"restored_size"`
	Root          wire.Hash `json:"restored_root"`
	Reason        string    `json:"reason"`
}

// beginning returns what the first entry of a state says about the epoch before. It has to be the only entry.
func (s *state) beginning(t *testing.T) restore {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.log) != 1 {
		t.Fatalf("%d entries", len(s.log))
	}
	first, err := entry.Parse(s.log[0])
	if err != nil {
		t.Fatal(err)
	}
	if first.Type != chain.Beginning || first.Version != 3 || first.Source != "spiffe://test/k13" ||
		first.Purpose != "system.checkpoint" || first.Previous != entry.Empty {
		t.Errorf("first entry %+v", first)
	}
	var said restore
	if err := json.Unmarshal(first.Fields, &said, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	return said
}

func TestAPermittedEpochBeginsAfterALoss(t *testing.T) {
	for name, test := range map[string]struct {
		// left and indexed are the numbers of entries in log and index.
		left, indexed uint64
		// signed has the sizes of the trees that were signed, and stamped says how many of them have a time stamp.
		signed    []uint64
		stamped   int
		witnessed uint64
	}{
		"only a checkpoint knows of it":        {2, 2, []uint64{1, 3, 4}, 1, 1},
		"the index knows more than was signed": {2, 4, []uint64{1, 2, 3}, 3, 3},
		"only the index knows of it":           {2, 4, []uint64{1, 2}, 2, 2},
		"nothing was signed":                   {2, 4, nil, 0, 0},
		"nothing about what is left":           {1, 4, []uint64{3}, 1, 3},
		"nothing is left in the log":           {0, 4, []uint64{1, 4}, 2, 4},
		"nothing is left at all":               {0, 0, []uint64{4}, 0, 0},
		"even less is left in the index":       {3, 1, []uint64{2, 4}, 1, 2},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over := four(t)
				over.signs(test.stamped, test.signed...)
				expected := restore{
					Epoch: 2, LostFrom: test.left, LostTo: 3, Size: test.left, Root: rootOf(over.log[:test.left]),
					Witnessed: test.witnessed, Reason: "backup_restore",
				}
				if test.witnessed > 0 {
					expected.WitnessedRoot = rootOf(over.log[:test.witnessed])
				}
				over.loses(test.left, test.indexed)
				over.may = permission(2)
				running, stop := start(t, over)
				if epoch, head := running.Position(); epoch != 2 || head.Size != 1 {
					halt, _ := running.Halted()
					t.Fatalf("epoch %d with %d entries: %v", epoch, head.Size, halt)
				}
				if said := over.next.beginning(t); said != expected {
					t.Errorf("it says %+v, expected %+v", said, expected)
				}
				if found, _, err := running.Search(t.Context(), 1, chain.Query{Limit: 10}); err != nil ||
					uint64(len(found)) != test.left {
					t.Errorf("%d entries of the epoch before, %v", len(found), err)
				}
				write(t, running, draft("5", "a"))
				stop()
				running, stop = start(t, over.next)
				defer stop()
				if place := write(t, running, draft("6", "a")); place[0].Sequence != 2 || running.Epoch() != 2 {
					t.Errorf("place %v in epoch %d after a restart", place, running.Epoch())
				}
			})
		})
	}
}

// refusals are the reasons why no epoch begins, although a checkpoint about four entries was signed and only two
// of them are left.
var refusals = map[string]struct {
	change func(*state)
	says   string
}{
	"nobody permits it":             {func(s *state) { s.may = chain.Permission{} }, "the log has 2 entries"},
	"the one after it is permitted": {func(s *state) { s.may = permission(3) }, "the next one is epoch 2"},
	"this one is permitted":         {func(s *state) { s.may = permission(1) }, "the next one is epoch 2"},
	"the permission has ended":      {func(s *state) { s.may.Until = time.Now() }, "the permission has ended"},
	"other entries were signed": {func(s *state) {
		s.signed.trees[0].Root = entry.Empty
	}, "are not those of the last checkpoint"},
	"the index says something else": {func(s *state) { s.leaves[1] = entry.Empty }, "differs in log and index"},
	"what is left was found wrong": {func(s *state) {
		s.suspect = &chain.Spot{Epoch: 1, Kind: "entries", First: 0, Second: 3}
		s.leaves[0] = entry.Empty
	}, "differs in log and index"},
	"it was signed before": {func(s *state) {
		s.signed.trees = append(s.signed.trees, signature{chain.Signed{Epoch: 2, Size: 1, Root: entry.Empty}, false})
	}, "epoch 2 has begun before"},
	"the index knows it": {func(s *state) {
		s.next = s.successor()
		s.next.leaves = []wire.Hash{entry.Empty}
	}, "it has begun before"},
}

func TestNoEpochBeginsWithoutPermissionOrWithAnythingWrong(t *testing.T) {
	for name, test := range refusals {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over := four(t)
				over.signs(1, 2, 4)
				over.loses(2, 2)
				over.may = permission(2)
				test.change(over)
				running, stop := start(t, over)
				defer stop()
				time.Sleep(10 * time.Second)
				halt, _ := running.Halted()
				if halt == nil || halt.Reason != chain.Consistency || !strings.Contains(halt.Error(), test.says) {
					t.Errorf("halt %v", halt)
				}
				if over.next != nil && len(over.next.log) > 0 || running.Epoch() != 1 {
					t.Errorf("epoch %d", running.Epoch())
				}
			})
		})
	}
}

// Somebody has changed the end of the log or of the index. No entry is lost, so a new epoch would only hide that.
func TestNoEpochBeginsWhenNothingIsLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := four(t)
		over.signs(0, 4)
		over.leaves[3], over.may = entry.Empty, permission(2)
		running, stop := start(t, over)
		defer stop()
		halt, _ := running.Halted()
		if halt == nil || halt.Reason != chain.Consistency || !strings.Contains(halt.Error(), "no entries are lost") {
			t.Errorf("halt %v", halt)
		}
		if over.next != nil {
			t.Error("the next epoch was opened")
		}
	})
}

// The first entry gets into the log or not, and the chain cannot know which. There is never a second one.
func TestABeginningThatFailsIsTriedAgain(t *testing.T) {
	for seed := range uint64(10) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over := four(t)
				over.signs(0, 4)
				over.loses(2, 4)
				over.may = permission(2)
				next := over.successor()
				over.next, next.random, next.chance = next, newState(seed).random, 0.6
				running, stop := start(t, over)
				defer stop()
				time.Sleep(2 * time.Minute)
				next.set(func() { next.chance = 0 })
				time.Sleep(2 * time.Second)
				if epoch, head := running.Position(); epoch != 2 || head.Size != 1 {
					t.Errorf("epoch %d with %d entries", epoch, head.Size)
				}
				next.beginning(t)
			})
		})
	}
}

// A permission is for one epoch. The next loss needs another one.
func TestAPermissionBeginsOneEpoch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := four(t)
		over.loses(2, 4)
		over.may = permission(2)
		running, stop := start(t, over)
		for _, key := range []string{"5", "6", "7"} {
			write(t, running, draft(key, "a"))
		}
		stop()
		second := over.next
		second.loses(2, 4)
		running, stop = start(t, second)
		if halt, _ := running.Halted(); halt == nil || !strings.Contains(halt.Error(), "the next one is epoch 3") {
			t.Errorf("halt %v", halt)
		}
		stop()
		second.may = permission(3)
		running, stop = start(t, second)
		defer stop()
		if said := second.next.beginning(t); said.Epoch != 3 || said.LostFrom != 2 || said.LostTo != 3 {
			t.Errorf("it says %+v", said)
		}
		for number, expected := range map[uint64]int{1: 2, 2: 2, 3: 1} {
			found, _, err := running.Search(t.Context(), number, chain.Query{Limit: 10})
			if err != nil || len(found) != expected {
				t.Errorf("%d entries in epoch %d, %v", len(found), number, err)
			}
		}
	})
}

// An epoch has to say what is left of the one before. So the end of the second one cannot be made up when its
// beginning is lost.
func TestAnEpochWithoutItsBeginningHasNoSuccessor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := four(t)
		over.loses(2, 4)
		over.may = permission(2)
		running, stop := start(t, over)
		write(t, running, draft("5", "a"))
		stop()
		second := over.next
		second.loses(0, 2)
		second.may = permission(3)
		running, stop = start(t, second)
		defer stop()
		if reason := halted(t, running); reason != chain.Consistency || second.next != nil {
			t.Errorf("reason %s, and the next epoch was opened: %t", reason, second.next != nil)
		}
	})
}
