package checkpoints_test

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
)

// outside returns the checkpoint of a tree as somebody has kept it outside of the installation, long before a
// test begins.
func (s *stage) outside(t *testing.T, of checkpoints.Tree) checkpoints.Known {
	t.Helper()
	return knownBy(t, s.keys, installation, of)
}

// knownBy returns the checkpoint of a tree with the name of an installation, signed with the given keys.
func knownBy(t *testing.T, keys *checkpointtest.Signer, name string, of checkpoints.Tree) checkpoints.Known {
	t.Helper()
	note := keys.Note(t, checkpoint.Checkpoint{
		Origin: checkpoint.Origin(name, of.Epoch), Size: of.Size, Root: of.Root,
	})
	created := wire.At(time.Date(1999, time.December, 31, 0, 0, 0, 0, time.UTC))
	return checkpoints.Known{Signed: checkpoints.Signed{Tree: of, Note: note, Created: created}}
}

// Log and register came back from the same backup, so they agree with each other.
func TestWhatIsKnownOutsideShowsThatEntriesAreLost(t *testing.T) {
	for name, known := range map[string]checkpoints.Tree{
		"more entries":                 treeOf(1, history("a", 12), 12),
		"another entry":                treeOf(1, history("b", 8), 8),
		"other entries before the end": treeOf(1, history("b", 5), 5),
	} {
		t.Run(name, func(t *testing.T) {
			of := newStage(t)
			of.grow(8)
			of.known = []checkpoints.Known{of.outside(t, known)}
			run(t, of, func(t *testing.T, running *checkpoints.Signer) {
				time.Sleep(soon)
				if looks := of.halted(t, running, 1); looks < 2 {
					t.Errorf("%d looks said that K13 is halted", looks)
				}
				if err := running.Complete(); err != nil {
					t.Errorf("the register is not complete: %v", err)
				}
				if _, last := running.Report(); last.Tree != known {
					t.Errorf("the last checkpoint is %+v", last.Tree)
				}
			})
		})
	}
}

func TestTwoTreesOfTheSameSizeWereSigned(t *testing.T) {
	of := newStage(t)
	of.grow(8)
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.expect(t, running, checkpoints.Ready, []uint64{8}, of.created(8))
	})
	of.known = []checkpoints.Known{of.outside(t, treeOf(1, history("b", 8), 8))}
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.halted(t, running, 1)
		if running.Complete() == nil {
			t.Error("the register is complete without what was kept outside")
		}
	})
}

func TestWhatTheTreeContainsChangesNothing(t *testing.T) {
	of := newStage(t)
	of.grow(8)
	of.known = []checkpoints.Known{of.outside(t, treeOf(1, of.tree, 5)), of.outside(t, treeOf(1, of.tree, 8))}
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.expect(t, running, checkpoints.Ready, []uint64{5, 8})
		of.grow(1)
		time.Sleep(soon)
		of.expect(t, running, checkpoints.Ready, []uint64{5, 8, 9}, of.created(9))
	})
}

func TestBeforeTheRegisterIsCompleteNothingIsSigned(t *testing.T) {
	for _, operation := range []string{"published", "keep"} {
		t.Run(operation, func(t *testing.T) {
			of := newStage(t)
			of.grow(8)
			of.known, of.down = []checkpoints.Known{of.outside(t, treeOf(1, of.tree, 5))}, operation
			run(t, of, func(t *testing.T, running *checkpoints.Signer) {
				of.expect(t, running, checkpoints.Delayed, nil)
				if running.Complete() == nil {
					t.Error("the register is complete without what was kept outside")
				}
				of.set(func() { of.down = "" })
				time.Sleep(soon)
				of.expect(t, running, checkpoints.Ready, []uint64{5, 8}, of.created(8))
				if err := running.Complete(); err != nil {
					t.Errorf("the register is not complete: %v", err)
				}
			})
		})
	}
}

func TestWhatAnybodyCanWriteIsNotKnown(t *testing.T) {
	five := treeOf(1, history("a", 5), 5)
	for name, forged := range map[string]func(t *testing.T, of *stage) checkpoints.Known{
		"signed by somebody else": func(t *testing.T, _ *stage) checkpoints.Known {
			return knownBy(t, checkpointtest.New(t, "1"), installation, five)
		},
		"about another installation": func(t *testing.T, of *stage) checkpoints.Known {
			return knownBy(t, of.keys, "another", five)
		},
		"about another epoch": func(t *testing.T, of *stage) checkpoints.Known {
			known := of.outside(t, treeOf(2, history("a", 5), 5))
			known.Epoch = 1
			return known
		},
		"about another size": func(t *testing.T, of *stage) checkpoints.Known {
			known := of.outside(t, five)
			known.Size = 6
			return known
		},
	} {
		t.Run(name, func(t *testing.T) {
			of := newStage(t)
			of.grow(8)
			of.known = []checkpoints.Known{forged(t, of)}
			run(t, of, func(t *testing.T, running *checkpoints.Signer) {
				of.expect(t, running, checkpoints.Delayed, nil)
				if running.Complete() == nil {
					t.Error("the register is complete with something that does not count")
				}
			})
		})
	}
}
