package checkpoints_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/transparency-dev/merkle/testonly"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
)

const (
	// soon brings the next look of a signer, and later the look with which the next checkpoint is due.
	soon, later = 5 * time.Second, time.Minute
)

func TestATreeThatGrowsIsSignedEveryMinute(t *testing.T) {
	of := newStage(t)
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.expect(t, running, checkpoints.Ready, nil)
		for range 60 { // five minutes with a new entry for every look
			of.grow(1)
			time.Sleep(soon)
		}
		of.expect(t, running, checkpoints.Ready, []uint64{1, 13, 25, 37, 49},
			of.created(1), of.created(13), of.created(25), of.created(37), of.created(49))
	})
}

func TestTenThousandEntriesDoNotWait(t *testing.T) {
	of := newStage(t)
	of.grow(1)
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.grow(9_999)
		time.Sleep(soon)
		of.expect(t, running, checkpoints.Ready, []uint64{1}, of.created(1))
		of.grow(1)
		time.Sleep(soon)
		of.expect(t, running, checkpoints.Ready, []uint64{1, 10_001}, of.created(10_001))
	})
}

func TestATreeThatDoesNotGrowIsSignedOnce(t *testing.T) {
	of := newStage(t)
	of.grow(8)
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		time.Sleep(time.Hour)
		of.expect(t, running, checkpoints.Ready, []uint64{8}, of.created(8))
	})
}

// forge returns a checkpoint as somebody makes it who can change the register but has no key of K18.
func forge(t *testing.T, of checkpoints.Tree) checkpoints.Signed {
	t.Helper()
	keys := checkpointtest.New(t, "1")
	note := keys.Note(t, checkpoint.Checkpoint{
		Origin: checkpoint.Origin(installation, of.Epoch), Size: of.Size, Root: of.Root,
	})
	return checkpoints.Signed{Tree: of, Note: note, Created: wire.Now(), Keys: keys.Keys}
}

// changes are what somebody can do to the log, to the register, or to both, after eight entries were
// signed. Those from "another entry and more" on have the tree of another history that is one entry longer.
var changes = map[string]func(t *testing.T, of *stage){
	"fewer entries": func(_ *testing.T, of *stage) { of.tree = history("a", 7) },
	"another entry": func(_ *testing.T, of *stage) { of.tree = history("b", 8) },
	"another epoch": func(_ *testing.T, of *stage) { of.epoch = 2 },
	"another root in the register": func(_ *testing.T, of *stage) {
		of.kept[0].Root = wire.SHA256([]byte("b"))
	},
	"another entry and more": func(_ *testing.T, of *stage) { of.tree = history("b", 9) },
	"and another root in the register": func(_ *testing.T, of *stage) {
		of.tree = history("b", 9)
		of.kept[0].Tree = treeOf(1, of.tree, 8)
	},
	"and something else than a note": func(_ *testing.T, of *stage) {
		of.tree, of.kept[0].Note = history("b", 9), []byte("mycelvion/example")
	},
}

// forgeries are checkpoints by a key that K18 does not know. That can be the fault of K18 as well, so the signer has
// another reason for its halt.
var forgeries = map[string]func(t *testing.T, of *stage){
	"another entry, more, and a forged checkpoint": func(t *testing.T, of *stage) {
		of.tree = history("b", 9)
		of.kept[0] = forge(t, treeOf(1, of.tree, 8))
	},
	"another entry, more, and a newer forged checkpoint": func(t *testing.T, of *stage) {
		of.tree = history("b", 10)
		of.kept = append(of.kept, forge(t, treeOf(1, of.tree, 9)))
	},
}

// Nothing is signed then, and K14 hears of it with every look. As soon as everything is as it was, signing
// goes on.
func TestWhatContradictsTheLastCheckpointIsNotSigned(t *testing.T) { changed(t, changes, halt) }

func TestAfterAForgedCheckpointNothingIsSigned(t *testing.T) { changed(t, forgeries, unconfirmed) }

// changed checks that the signer halts after every change and says so with an event, and goes on afterwards.
func changed(t *testing.T, changes map[string]func(t *testing.T, of *stage), event string) {
	t.Helper()
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			of := newStage(t)
			of.grow(8)
			run(t, of, func(t *testing.T, running *checkpoints.Signer) {
				of.expect(t, running, checkpoints.Ready, []uint64{8}, of.created(8))
				var tree *testonly.Tree
				var kept []checkpoints.Signed
				var count int
				of.set(func() {
					tree, kept = of.tree, slices.Clone(of.kept)
					change(t, of)
					count = len(of.kept)
				})
				time.Sleep(later + soon)
				if looks := of.haltedBy(t, running, count, event); looks < 2 {
					t.Errorf("%d looks said that K13 is halted", looks)
				}
				of.set(func() { of.tree, of.epoch, of.kept = tree, 1, kept })
				of.grow(1)
				time.Sleep(soon)
				of.expect(t, running, checkpoints.Ready, []uint64{8, 9}, event, of.created(9))
			})
		})
	}
}

func TestWithoutAnAnswerNothingIsSigned(t *testing.T) {
	for _, operation := range []string{"last", "tree", "published", "proof", "keys", "sign", "add"} {
		t.Run(operation, func(t *testing.T) {
			of := newStage(t)
			of.grow(8)
			run(t, of, func(t *testing.T, running *checkpoints.Signer) {
				of.expect(t, running, checkpoints.Ready, []uint64{8}, of.created(8))
				of.set(func() { of.down = operation })
				of.grow(1)
				time.Sleep(later)
				of.expect(t, running, checkpoints.Delayed, []uint64{8})
				of.set(func() { of.down = "" })
				time.Sleep(soon)
				of.expect(t, running, checkpoints.Ready, []uint64{8, 9}, of.created(9))
			})
		})
	}
}

func TestAContradictionStandsUntilAComparisonEndsIt(t *testing.T) {
	of := newStage(t)
	of.grow(8)
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.expect(t, running, checkpoints.Ready, []uint64{8}, of.created(8))
		tree := of.tree
		of.set(func() { of.tree = history("a", 7) })
		time.Sleep(soon)
		of.set(func() { of.down = "tree" })
		time.Sleep(2 * soon)
		if looks := of.halted(t, running, 1); looks != 3 {
			t.Errorf("%d looks said that K13 is halted", looks)
		}
		of.set(func() { of.tree, of.down = tree, "" })
		time.Sleep(soon)
		of.expect(t, running, checkpoints.Ready, []uint64{8}, halt) // the look began before anybody knew
		time.Sleep(soon)
		of.expect(t, running, checkpoints.Ready, []uint64{8})
	})
}

func TestARegisterThatLostTheLastCheckpointGetsItBack(t *testing.T) {
	of := newStage(t)
	of.grow(8)
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.grow(1)
		time.Sleep(later)
		of.set(func() { of.kept = of.kept[:1] })
		time.Sleep(soon)
		of.expect(t, running, checkpoints.Ready, []uint64{8, 9}, of.created(8), of.created(9))
		// The first eight entries are the same, so the older checkpoint would let this pass.
		of.set(func() {
			of.kept, of.tree = of.kept[:1], history("a", 8)
			of.tree.AppendData([]byte("b"), []byte("c"))
		})
		time.Sleep(later + soon)
		of.halted(t, running, 2)
	})
}

func TestANewProcessGoesOnFromTheLastCheckpoint(t *testing.T) {
	of := newStage(t)
	of.grow(8)
	synctest.Test(t, func(t *testing.T) {
		_, end := of.start(t)
		time.Sleep(time.Second)
		end()
		time.Sleep(time.Hour)
		of.grow(1)
		running, end := of.start(t)
		time.Sleep(time.Second)
		of.expect(t, running, checkpoints.Ready, []uint64{8, 9}, of.created(8), of.created(9))
		end()
		of.set(func() { of.tree = history("b", 20) })
		time.Sleep(time.Hour)
		running, end = of.start(t)
		time.Sleep(time.Second)
		of.halted(t, running, 2)
		end()
	})
}

// Both look at the same moments, so either one is overtaken or it sees what the other has signed.
func TestOfTwoProcessesOneSigns(t *testing.T) {
	of := newStage(t)
	of.grow(8)
	run(t, of, func(t *testing.T, one *checkpoints.Signer) {
		of.expect(t, one, checkpoints.Ready, []uint64{8}, of.created(8))
		time.Sleep(3 * time.Second)
		other, end := of.start(t)
		time.Sleep(2 * time.Second)
		for range 24 { // two minutes
			of.grow(1)
			time.Sleep(soon)
		}
		of.expect(t, one, checkpoints.Ready, []uint64{8, 19, 31}, of.created(19), of.created(31))
		of.expect(t, other, checkpoints.Ready, []uint64{8, 19, 31})
		end()
	})
}

func TestOldCheckpointsCountAfterAChangeOfKeys(t *testing.T) {
	of := newStage(t)
	of.grow(8)
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		next := checkpointtest.New(t, "2")
		of.set(func() { of.keys, of.published = next, slices.Concat(of.published, next.Keys) })
		of.grow(1)
		time.Sleep(later)
		of.expect(t, running, checkpoints.Ready, []uint64{8, 9}, of.created(8), of.created(9))
		// K18 does not know the key of the last checkpoint any more, so nobody can tell who has signed it.
		of.set(func() { of.published = of.published[:2] })
		of.grow(1)
		time.Sleep(later)
		of.haltedBy(t, running, 2, unconfirmed)
	})
}

// K18 changes the keys while the unit remembers the old ones. After a usual change it goes on with the same look.
// After an emergency rotation the last checkpoint counts only with a record in K18. Without it the new key signs
// nothing, although the unit has looked at that checkpoint with the keys that it remembers.
func TestAKeyIsReplacedBetweenTheCheckAndTheSignature(t *testing.T) {
	for name, test := range map[string]struct {
		locked, lost bool
	}{
		"usual change":                          {false, false},
		"emergency rotation":                    {true, false},
		"emergency rotation without the record": {true, true},
	} {
		t.Run(name, func(t *testing.T) {
			of := newStage(t)
			of.grow(8)
			run(t, of, func(t *testing.T, running *checkpoints.Signer) {
				of.expect(t, running, checkpoints.Ready, []uint64{8}, of.created(8))
				old := of.keys
				of.rotate(t)
				of.set(func() {
					of.remembered = old
					if !test.locked {
						of.locked, of.published = nil, slices.Concat(old.Keys, of.published)
					}
					if test.lost {
						of.made = nil
					}
				})
				of.grow(1)
				time.Sleep(later)
				if test.lost {
					of.haltedBy(t, running, 1, unconfirmed)
					return
				}
				of.expect(t, running, checkpoints.Ready, []uint64{8, 9}, of.created(9))
				if (len(of.changes) == 1) != test.locked {
					t.Errorf("changes %+v", of.changes)
				}
			})
		})
	}
}

// The other process has signed with a new key that this one has not heard of.
func TestACheckpointByANewKeyIsCheckedWithNewKeys(t *testing.T) {
	of := newStage(t)
	of.grow(8)
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		old, next := of.keys, checkpointtest.New(t, "2")
		of.grow(1)
		known := knownBy(t, next, installation, treeOf(1, of.tree, 9))
		known.Keys = next.Keys
		known.Created = wire.Now()
		of.set(func() {
			of.keys, of.remembered, of.published = next, old, slices.Concat(old.Keys, next.Keys)
			of.insert(known.Signed)
		})
		of.grow(1)
		time.Sleep(later)
		of.expect(t, running, checkpoints.Ready, []uint64{8, 9, 10}, of.created(8), of.created(10))
	})
}

func TestACheckpointCountsAlsoWhenNobodyHearsOfIt(t *testing.T) {
	of := newStage(t)
	of.grow(8)
	of.down = "publish"
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.expect(t, running, checkpoints.Ready, []uint64{8})
	})
}

func TestAClockThatWasSetBackHoldsNothingUp(t *testing.T) {
	of := newStage(t)
	of.grow(8)
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.set(func() { of.kept[0].Created = wire.At(time.Now().Add(time.Hour)) })
		of.grow(1)
		time.Sleep(soon)
		of.expect(t, running, checkpoints.Ready, []uint64{8, 9}, of.created(8), of.created(9))
	})
}
