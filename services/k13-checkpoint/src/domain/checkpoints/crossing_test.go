package checkpoints_test

import (
	"encoding/json/v2"
	"maps"
	"testing"
	"testing/synctest"
	"time"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/merkle/testonly"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
)

// restore ends the epoch of the last checkpoint as a restore does that has lost entries: only some are left, and
// a new tree begins with an entry that says so. The test can change what it says.
func (s *stage) restore(t *testing.T, left int, changes map[string]any) {
	t.Helper()
	s.set(func() {
		last, stamped := s.last(checkpoints.Which{}), s.last(checkpoints.Which{Stamped: true})
		back := history("a", left)
		said := map[string]any{
			"epoch": last.Epoch + 1, "lost_from": left, "lost_to": last.Size - 1,
			"last_witnessed_checkpoint": stamped.Size, "last_witnessed_root": stamped.Root,
			"restored_size": left, "restored_root": hashOf(back.Hash()), "reason": "backup_restore",
		}
		maps.Copy(said, changes)
		s.past[last.Epoch] = back
		s.begin(t, last.Epoch+1, map[string]any{
			"type": "system.restore", "time": wire.Now(), "source": "spiffe://" + installation + "/k13", "fields": said,
		})
	})
}

// begin replaces the tree by that of an epoch with one entry. The caller holds the lock.
func (s *stage) begin(t *testing.T, epoch uint64, entry any) {
	t.Helper()
	content, err := wire.Canonical(entry)
	if err != nil {
		t.Fatal(err)
	}
	s.epoch, s.first, s.tree = epoch, content, testonly.New(rfc6962.DefaultHasher)
	s.tree.AppendData(content)
}

// change replaces the first entry of the second epoch by a changed one. The caller holds the lock.
func (s *stage) change(t *testing.T, change func(entry map[string]any)) {
	t.Helper()
	var entry map[string]any
	if err := json.Unmarshal(s.first, &entry); err != nil {
		t.Fatal(err)
	}
	change(entry)
	s.begin(t, 2, entry)
}

// after runs a test with a signer that has signed trees of 8 and of 12 entries. The first one has had a time stamp
// for two hours.
func after(t *testing.T, of *stage, test func(t *testing.T, running *checkpoints.Signer)) {
	t.Helper()
	of.grow(8)
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.set(func() { of.stamped[of.kept[0].Tree] = wire.Now() })
		time.Sleep(2 * time.Hour)
		of.grow(4)
		time.Sleep(later)
		of.expect(t, running, checkpoints.Ready, []uint64{8, 12}, of.created(8), of.created(12))
		test(t, running)
	})
}

// What came back gets a checkpoint of its own, unless it has one. The acceptor can know of more than was signed.
func TestANewEpochIsSignedAtOnce(t *testing.T) {
	for name, one := range map[string]struct {
		left    int
		reached uint64
		isNew   bool
		signed  []uint64
	}{
		"more came back than one tree":        {10, 12, true, []uint64{8, 10, 12, 1}},
		"a tree that was signed came back":    {8, 12, false, []uint64{8, 12, 1}},
		"nothing came back":                   {0, 12, false, []uint64{8, 12, 1}},
		"everything that was signed is there": {12, 15, false, []uint64{8, 12, 1}},
		"more is there than was signed":       {13, 15, true, []uint64{8, 12, 13, 1}},
	} {
		t.Run(name, func(t *testing.T) {
			of := newStage(t)
			after(t, of, func(t *testing.T, running *checkpoints.Signer) {
				of.restore(t, one.left, map[string]any{"lost_to": one.reached - 1})
				time.Sleep(soon)
				left := treeOf(1, of.past[1], of.past[1].Size())
				events := []string{of.created(1)}
				if one.isNew {
					events = []string{of.createdIn(1, left.Size), of.created(1)}
				}
				of.expect(t, running, checkpoints.Ready, one.signed, events...)
				closed := checkpoints.Closed{Restored: left, Reached: one.reached}
				if of.closed[1] != closed {
					t.Errorf("the epoch has ended with %+v, expected %+v", of.closed[1], closed)
				}
				of.grow(2)
				time.Sleep(later)
				of.expect(t, running, checkpoints.Ready, append(one.signed, 3), of.created(3))
			})
		})
	}
}

// epochs are beginnings of a new epoch that say less than what was signed, or something else. Ten entries came
// back.
var epochs = map[string]map[string]any{
	"less was lost than was signed":           {"lost_to": 10},
	"nothing was lost":                        {"lost_to": 9},
	"entries are neither lost nor back":       {"lost_from": 11},
	"other entries came back":                 {"restored_root": hashOf(history("b", 10).Hash())},
	"fewer entries came back":                 {"restored_size": 9, "lost_from": 9},
	"it is another epoch":                     {"epoch": 3},
	"it is the same epoch":                    {"epoch": 1},
	"nothing had a time stamp":                {"last_witnessed_checkpoint": 0, "last_witnessed_root": ""},
	"another tree had a time stamp":           {"last_witnessed_root": hashOf(history("b", 8).Hash())},
	"an older tree had the last time stamp":   {"last_witnessed_checkpoint": 7},
	"a tree nobody signed had a time stamp":   {"last_witnessed_checkpoint": 13},
	"nothing came back and still has a root":  {"restored_size": 0, "lost_from": 0},
	"the size of what came back is no number": {"restored_size": "ten"},
}

func TestAnEpochThatSaysSomethingElseIsNotSigned(t *testing.T) {
	for name, changes := range epochs {
		t.Run(name, func(t *testing.T) {
			of := newStage(t)
			after(t, of, func(t *testing.T, running *checkpoints.Signer) {
				of.restore(t, 10, changes)
				time.Sleep(3 * soon)
				if looks := of.halted(t, running, 2); looks < 2 || len(of.closed) != 0 {
					t.Errorf("%d looks said that K13 is halted; closed: %v", looks, of.closed)
				}
				of.restore(t, 10, nil)
				time.Sleep(soon)
				of.expect(t, running, checkpoints.Ready, []uint64{8, 10, 12, 1},
					halt, of.createdIn(1, 10), of.created(1))
			})
		})
	}
}

// The service for time stamps goes on while the acceptor begins an epoch. A time stamp that the acceptor cannot
// have heard of may be missing in the first entry.
func TestATimeStampThatComesMeanwhileNeedNotBeNamed(t *testing.T) {
	for name, one := range map[string]struct {
		before time.Duration
		names  int
		state  checkpoints.State
	}{
		"it came long before the entry":               {61 * time.Minute, 8, checkpoints.Halted},
		"it came shortly before the entry":            {59 * time.Minute, 8, checkpoints.Ready},
		"it came after the entry":                     {-time.Second, 8, checkpoints.Ready},
		"it came shortly before, and it is named":     {time.Second, 12, checkpoints.Ready},
		"it came shortly before, and an older one is": {time.Second, 7, checkpoints.Halted},
	} {
		t.Run(name, func(t *testing.T) {
			of := newStage(t)
			after(t, of, func(t *testing.T, running *checkpoints.Signer) {
				of.set(func() { of.stamped[of.kept[1].Tree] = wire.At(time.Now().Add(-one.before)) })
				root := hashOf(history("a", one.names).Hash())
				of.restore(t, 10, map[string]any{
					"last_witnessed_checkpoint": one.names, "last_witnessed_root": root,
				})
				time.Sleep(soon)
				if state, _ := running.Report(); state != one.state {
					t.Errorf("%s because of %v", state, running.Fault())
				}
			})
		})
	}
}

func TestWhatDoesNotBeginAnEpochIsNotSigned(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, of *stage){
		"another entry": func(t *testing.T, of *stage) {
			of.begin(t, 2, map[string]any{
				"type": "system.boot", "time": wire.Now(), "fields": map[string]any{"epoch": 2},
			})
		},
		"an entry without a time": func(t *testing.T, of *stage) {
			of.change(t, func(entry map[string]any) { delete(entry, "time") })
		},
		"an entry by another unit of K13": func(t *testing.T, of *stage) {
			of.change(t, func(entry map[string]any) {
				entry["source"] = "spiffe://" + installation + "/k13-checkpoint"
			})
		},
		"an entry of another installation": func(t *testing.T, of *stage) {
			of.change(t, func(entry map[string]any) { entry["source"] = "spiffe://other/k13" })
		},
		"an entry that is not in the tree": func(_ *testing.T, of *stage) {
			of.tree = history("b", 1)
		},
		"an epoch too many": func(_ *testing.T, of *stage) { of.epoch = 3 },
		"a tree that is not what came back": func(_ *testing.T, of *stage) {
			of.past[1] = history("b", 10)
		},
	} {
		t.Run(name, func(t *testing.T) {
			of := newStage(t)
			after(t, of, func(t *testing.T, running *checkpoints.Signer) {
				of.restore(t, 10, nil)
				of.set(func() { change(t, of) })
				time.Sleep(3 * soon)
				if looks := of.halted(t, running, 2); looks < 2 || len(of.closed) != 0 {
					t.Errorf("%d looks said that K13 is halted; closed: %v", looks, of.closed)
				}
			})
		})
	}
}

func TestWithoutAnAnswerNoEpochBegins(t *testing.T) {
	for _, operation := range []string{"closed", "first", "last", "published", "proof", "keys", "sign", "cross"} {
		t.Run(operation, func(t *testing.T) {
			of := newStage(t)
			after(t, of, func(t *testing.T, running *checkpoints.Signer) {
				of.restore(t, 10, nil)
				of.set(func() { of.down = operation })
				time.Sleep(3 * soon)
				of.expect(t, running, checkpoints.Delayed, []uint64{8, 12})
				if len(of.closed) != 0 {
					t.Errorf("closed: %v", of.closed)
				}
				of.set(func() { of.down = "" })
				time.Sleep(soon)
				of.expect(t, running, checkpoints.Ready, []uint64{8, 10, 12, 1}, of.createdIn(1, 10), of.created(1))
			})
		})
	}
}

// The register is restored as well, or a server took over too early.
func TestARegisterWithoutTheBeginningOfAnEpochGetsIt(t *testing.T) {
	of := newStage(t)
	after(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.restore(t, 10, nil)
		time.Sleep(soon)
		of.grow(2)
		time.Sleep(later)
		of.expect(t, running, checkpoints.Ready, []uint64{8, 10, 12, 1, 3},
			of.createdIn(1, 10), of.created(1), of.created(3))
		whole := of.closed[1]
		of.set(func() { of.kept, of.closed = of.kept[:1], map[uint64]checkpoints.Closed{} })
		time.Sleep(soon)
		of.expect(t, running, checkpoints.Ready, []uint64{8, 10, 3}, of.createdIn(1, 10))
		if of.closed[1] != whole {
			t.Errorf("the epoch has ended with %+v, not with %+v", of.closed[1], whole)
		}
		if _, last := running.Report(); last.Tree != treeOf(2, of.tree, 3) {
			t.Errorf("the last checkpoint is %+v", last.Tree)
		}
	})
}

func TestAnEmptyRegisterGetsWhatIsLeft(t *testing.T) {
	of := newStage(t)
	after(t, of, func(t *testing.T, _ *checkpoints.Signer) { of.restore(t, 10, nil) })
	of.kept, of.stamped, of.heard = nil, nil, nil
	of.grow(1)
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.expect(t, running, checkpoints.Ready, []uint64{10, 2}, of.createdIn(1, 10), of.created(2))
	})
}

func TestOfTwoProcessesOneBeginsTheEpoch(t *testing.T) {
	of := newStage(t)
	after(t, of, func(t *testing.T, one *checkpoints.Signer) {
		time.Sleep(3 * time.Second)
		other, end := of.start(t)
		time.Sleep(2 * time.Second)
		of.restore(t, 10, nil)
		time.Sleep(soon)
		of.expect(t, one, checkpoints.Ready, []uint64{8, 10, 12, 1}, of.createdIn(1, 10), of.created(1))
		of.expect(t, other, checkpoints.Ready, []uint64{8, 10, 12, 1})
		end()
	})
}

// Whoever has kept a checkpoint of the epoch that has ended sees whether it is about entries that came back or
// about entries that the evidence chain says are lost.
func TestWhatIsKnownOutsideOfAnEpochThatHasEnded(t *testing.T) {
	for name, one := range map[string]struct {
		known checkpoints.Tree
		state checkpoints.State
	}{
		"it came back":                   {treeOf(1, history("a", 5), 5), checkpoints.Ready},
		"it is lost":                     {treeOf(1, history("a", 11), 11), checkpoints.Ready},
		"more is lost than it says":      {treeOf(1, history("a", 13), 13), checkpoints.Halted},
		"other entries came back":        {treeOf(1, history("b", 5), 5), checkpoints.Halted},
		"it is of an epoch nobody knows": {treeOf(3, history("a", 5), 5), checkpoints.Halted},
	} {
		t.Run(name, func(t *testing.T) {
			of := newStage(t)
			after(t, of, func(t *testing.T, _ *checkpoints.Signer) {
				of.restore(t, 10, nil)
				time.Sleep(soon)
			})
			of.known, of.heard = []checkpoints.Known{of.outside(t, one.known)}, nil
			synctest.Test(t, func(t *testing.T) {
				running, end := of.start(t)
				defer end()
				time.Sleep(time.Second)
				if state, _ := running.Report(); state != one.state {
					t.Errorf("%s because of %v", state, running.Fault())
				}
			})
		})
	}
}
