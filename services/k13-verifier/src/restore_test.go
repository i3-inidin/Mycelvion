package main

import (
	"maps"
	"testing"
	"time"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/merkle/testonly"
)

// afterLoss returns an installation that had 30 entries and a time stamp over them, and that got back 25 of them
// from a backup. Its second epoch begins a day later with what is said about that.
func afterLoss(t *testing.T, first func(second *history, said object)) *sample {
	t.Helper()
	s := newSample(t)
	restored := s.epochs[0]
	restored.grow(5)
	restored.sign(false)
	gone := &history{of: s, number: 1, tree: testonly.New(rfc6962.DefaultHasher)}
	gone.grow(30)
	lost := s.signed(1, 30, gone.tree.HashAt(30), true)
	lost["lost"] = true
	restored.signed = append(restored.signed, lost)
	second := s.epoch()
	first(second, object{
		"epoch": 2, "lost_from": 25, "lost_to": 29,
		"last_witnessed_checkpoint": 30, "last_witnessed_root": hash(gone.tree.HashAt(30)),
		"restored_size": 25, "restored_root": hash(restored.tree.HashAt(25)), "reason": "backup_restore",
	})
	second.grow(3)
	second.sign(true)
	return s
}

// restoring returns how an epoch begins with a restore that says something else than what is right.
func restoring(changes object) func(*history, object) {
	return func(second *history, said object) {
		maps.Copy(said, changes)
		second.add("system.restore", "k13", said)
	}
}

func TestANewEpochIsValidWhenItSaysWhatWasLost(t *testing.T) {
	s := afterLoss(t, restoring(nil))
	path := written(t, s.lines())
	checked(t, valid, "began after a restore (backup_restore) that lost the entries 25 to 29 of the epoch before",
		append(s.trust(), path)...)
	checked(t, valid, "checkpoints: 4, the last one over 25 entries, and 1 over entries that were lost",
		append(s.trust(), path)...)

	s.epochs = s.epochs[1:]
	s.selection = object{"from": "2026-12-14T16:00:00.000Z"}
	checked(t, valid, "what stands in the epochs before epoch 2", append(s.trust(), written(t, s.lines()))...)
	s.selection = object{}
	checked(t, notValid, "the epochs from 1 to 1 are missing", append(s.trust(), written(t, s.lines()))...)
}

// A later release can say it in another way. This program cannot judge that, so it must not call it a fault.
func TestARestoreInANewerVersionIsNoFault(t *testing.T) {
	s := afterLoss(t, func(second *history, _ object) {
		second.change("system.restore", "k13", object{"epoch": "two"}, object{"version": 99})
	})
	checked(t, incomplete, "epoch 2, entry 0: what this system.restore says, and whether it may stand there. "+
		"This program does not know version 99 of it", append(s.trust(), written(t, s.lines()))...)
}

func TestARestoreThatWasMadeUpIsFound(t *testing.T) {
	early := newSample(t).epochs[0].tree
	for name, each := range map[string]struct {
		first    func(*history, object)
		sentence string
	}{
		"fewer entries came back": {restoring(object{"restored_size": 20, "restored_root": hash(early.HashAt(20))}),
			"it says that 20 entries were restored"},
		"other entries came back": {restoring(object{"restored_root": hash(early.HashAt(20))}),
			"it says that 25 entries were restored"},
		"less was lost": {restoring(object{"lost_to": 27}),
			"it names the entries 25 to 27 as lost. At least those from 25 to 29 are"},
		"the last time stamp was an older one": {restoring(object{
			"last_witnessed_checkpoint": 15, "last_witnessed_root": hash(early.HashAt(15)),
		}), "it names 15 as the size of the last checkpoint with a time stamp"},
		"the time stamp was over something else": {restoring(object{"last_witnessed_root": hash(early.HashAt(15))}),
			"it names 30 as the size of the last checkpoint with a time stamp"},
		"it begins another epoch": {restoring(object{"epoch": 3}), "it says that it begins epoch 3"},
		"nobody says anything": {func(second *history, _ object) { second.grow(1) },
			"epoch 2, entry 0: an epoch after the first one begins with a system.restore"},
	} {
		t.Run(name, func(t *testing.T) {
			s := afterLoss(t, each.first)
			checked(t, notValid, each.sentence, append(s.trust(), written(t, s.lines()))...)
		})
	}
}

func TestALossNeedsSomebodyOutsideWhoSawIt(t *testing.T) {
	s := afterLoss(t, restoring(nil))
	first := s.epochs[0]

	whole := first.signed
	first.signed = whole[:4]
	checked(t, notValid, "In epoch 1 no checkpoint about that tree has one",
		append(s.trust(), written(t, s.lines()))...)

	first.signed = plain(t, whole)
	for _, line := range first.signed {
		delete(line["checkpoint"].(object), "timestamp_token")
	}
	checked(t, incomplete, "epoch 2: what was lost before it. No checkpoint of epoch 1 has a time stamp",
		append(s.trust(), written(t, s.lines()))...)

	first.signed = whole
	s.epochs = s.epochs[:1]
	checked(t, notValid, "epoch 1: 1 checkpoints are said to be lost, but no restore says so",
		append(s.trust(), written(t, s.lines()))...)
}

// All 20 entries that a checkpoint is about came back.
func TestALossThatNoCheckpointShows(t *testing.T) {
	for name, each := range map[string]struct {
		from, to, expected int
		sentence           string
	}{
		"the installation names it": {20, 22, valid,
			"epoch 1: whether the entries 20 to 22 were there before the restore. No checkpoint is about them"},
		"nothing was lost": {20, 19, notValid, "nothing was lost, so there was no reason for a new epoch"},
		"entries are neither lost nor back": {21, 22, notValid,
			"it names the entries 21 to 22 as lost. At least those from 20 to 22 are"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSample(t)
			first := s.epochs[0]
			second := s.epoch()
			second.add("system.restore", "k13", object{
				"epoch": 2, "lost_from": each.from, "lost_to": each.to, "last_witnessed_checkpoint": 15,
				"last_witnessed_root": hash(first.tree.HashAt(15)), "restored_size": 20,
				"restored_root": hash(first.tree.HashAt(20)), "reason": "storage_loss",
			})
			second.sign(true)
			checked(t, each.expected, each.sentence, append(s.trust(), written(t, s.lines()))...)
		})
	}
}

// K13 goes on asking for time stamps while it writes the entry about a loss.
func TestATimeStampThatCameMeanwhileNeedNotBeNamed(t *testing.T) {
	const older = "it names 15 as the size of the last checkpoint with a time stamp. Checkpoint 30 has had one since"
	early := newSample(t).epochs[0].tree
	for name, each := range map[string]struct {
		before   time.Duration
		expected int
		sentence string
	}{
		"it came long before the entry":    {61 * time.Minute, notValid, older},
		"it came shortly before the entry": {59 * time.Minute, valid, "\nVALID."},
		"it came after the entry":          {-time.Minute, valid, "\nVALID."},
	} {
		t.Run(name, func(t *testing.T) {
			s := afterLoss(t, restoring(object{
				"last_witnessed_checkpoint": 15, "last_witnessed_root": hash(early.HashAt(15)),
			}))
			s.now = time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC).Add(-each.before)
			lost := s.epochs[0].signed[4]["checkpoint"].(object)
			lost["timestamp_token"] = s.stampOf([]byte(lost["note"].(string)))
			path, trust := written(t, s.lines()), s.trust()
			checked(t, each.expected, each.sentence, append(trust, path)...)
			checked(t, incomplete, "epoch 2: whether checkpoint 30 of epoch 1 had its time stamp before the restore",
				append(trust[:2:2], path)...)
		})
	}
}
