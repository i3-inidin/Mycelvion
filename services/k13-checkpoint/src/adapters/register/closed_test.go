package register

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

func TestTheLastOneOfThoseThatAreLookedAt(t *testing.T) {
	register, keys := open(t), checkpointtest.New(t, "1")
	register.add(t, checkpoints.Tree{}, signed(t, keys, 1, 3), signed(t, keys, 1, 8), signed(t, keys, 1, 12),
		signed(t, keys, 2, 1), signed(t, keys, 2, 5))
	early, late := over(1, 3), over(1, 8)
	early.Time = wire.At(noon)
	for _, stamp := range []stamps.Stamp{early, late} {
		if _, err := register.Stamps().Add(t.Context(), stamp); err != nil {
			t.Fatal(err)
		}
	}
	before := wire.At(late.Time.Add(-time.Millisecond))
	for name, one := range map[string]struct {
		of          checkpoints.Which
		epoch, size uint64
	}{
		"all":                       {checkpoints.Which{}, 2, 5},
		"an epoch":                  {checkpoints.Which{Epoch: 1}, 1, 12},
		"an epoch, up to a size":    {checkpoints.Which{Epoch: 1, Within: 11}, 1, 8},
		"up to a size":              {checkpoints.Which{Within: 4}, 2, 1},
		"with a time stamp":         {checkpoints.Which{Stamped: true}, 1, 8},
		"with one from that moment": {checkpoints.Which{Stamped: true, Until: late.Time}, 1, 8},
		"with one from before":      {checkpoints.Which{Stamped: true, Until: before}, 1, 3},
		"all together":              {checkpoints.Which{Epoch: 1, Within: 7, Stamped: true}, 1, 3},
		"an epoch, but no stamp":    {checkpoints.Which{Epoch: 2, Stamped: true}, 0, 0},
		"an epoch, but all greater": {checkpoints.Which{Epoch: 1, Within: 2}, 0, 0},
		"an epoch that never was":   {checkpoints.Which{Epoch: 3}, 0, 0},
	} {
		found, err := register.Last(t.Context(), one.of)
		if errors.Is(err, checkpoints.ErrNotFound) {
			err = nil
		}
		if err != nil || found.Epoch != one.epoch || found.Size != one.size {
			t.Errorf("%s: %+v, %v", name, found.Tree, err)
		}
	}
}

// crossing returns the change to epoch 2 after a loss of everything but some entries of epoch 1.
func crossing(t *testing.T, after checkpoints.Tree, restored uint64) checkpoints.Crossing {
	t.Helper()
	keys := checkpointtest.New(t, "1")
	left, first := signed(t, keys, 1, restored), signed(t, keys, 2, 1)
	return checkpoints.Crossing{
		Closed: checkpoints.Closed{Restored: left.Tree, Reached: 12},
		After:  after, Checkpoints: []checkpoints.Signed{left, first},
	}
}

func TestAnEpochEndsOnce(t *testing.T) {
	register, keys := open(t), checkpointtest.New(t, "1")
	last := signed(t, keys, 1, 12)
	register.add(t, checkpoints.Tree{}, signed(t, keys, 1, 8), last)
	if _, err := register.Closed(t.Context(), 1); !errors.Is(err, checkpoints.ErrNotFound) {
		t.Errorf("before it has ended: %v", err)
	}
	change := crossing(t, last.Tree, 10)
	if err := register.Cross(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	if closed, err := register.Closed(t.Context(), 1); err != nil || closed != change.Closed {
		t.Errorf("it has ended with %+v, %v", closed, err)
	}
	for _, expected := range change.Checkpoints {
		found, err := register.Find(t.Context(), expected.Epoch, expected.Size)
		same(t, expected, found, err)
	}
	if err := register.Cross(t.Context(), change); !errors.Is(err, checkpoints.ErrOvertaken) {
		t.Errorf("a second time after the same checkpoint: %v", err)
	}

	// Whoever finds the first checkpoint of the new epoch may say the same again, but nothing else.
	change.After, change.Checkpoints = change.Checkpoints[1].Tree, change.Checkpoints[:1]
	if err := register.Cross(t.Context(), change); err != nil {
		t.Errorf("the same again: %v", err)
	}
	other := crossing(t, change.After, 9)
	other.Checkpoints = other.Checkpoints[:1]
	if err := register.Cross(t.Context(), other); !errors.Is(err, checkpoints.ErrContradiction) {
		t.Errorf("another end: %v", err)
	}
	if _, err := register.Find(t.Context(), 1, 9); !errors.Is(err, checkpoints.ErrNotFound) {
		t.Errorf("what was refused is there: %v", err)
	}
}

// What K18 does not confirm comes into the evidence chain together with the epoch, and has no place in its journal.
func TestAChangeOfTheKeyComesWithItsEpoch(t *testing.T) {
	register, keys := open(t), checkpointtest.New(t, "1")
	last := signed(t, keys, 1, 12)
	register.add(t, checkpoints.Tree{}, last)
	change := crossing(t, last.Tree, 10)
	change.Changes = []checkpoints.KeyChange{{
		Epoch: 1, Size: 12, Root: wire.SHA256(nil), Locked: []string{"k13.checkpoint/classical@1"},
		LockedAt: wire.At(time.Date(2026, time.December, 31, 12, 0, 0, 0, time.UTC)),
		Keys:     []string{"k13.checkpoint/classical@2"},
	}}
	if err := register.Cross(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	entry := `system.checkpoint_key@1 {"epoch":1,"size":12,"root":"` + string(wire.SHA256(nil)) +
		`","locked_keys":["k13.checkpoint/classical@1"],"locked_at":"2026-12-31T12:00:00.000Z",` +
		`"keys":["k13.checkpoint/classical@2"],"confirmed":false}`
	if entries := register.Stamps().written(t); !slices.Equal(entries, []string{entry}) {
		t.Errorf("entries %q", entries)
	}
}

func TestAnEpochOfWhichNothingCameBack(t *testing.T) {
	register, keys := open(t), checkpointtest.New(t, "1")
	last := signed(t, keys, 1, 12)
	register.add(t, checkpoints.Tree{}, last)
	change := crossing(t, last.Tree, 1)
	change.Restored, change.Checkpoints = checkpoints.Tree{Epoch: 1, Root: checkpoints.Nothing}, change.Checkpoints[1:]
	if err := register.Cross(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	if closed, err := register.Closed(t.Context(), 1); err != nil || closed != change.Closed {
		t.Errorf("it has ended with %+v, %v", closed, err)
	}
}

// Ten entries came back, and the last time stamps are over 5 and over 12.
func TestATimeStampOverLostEntriesCoversNothingElse(t *testing.T) {
	register, keys := open(t), checkpointtest.New(t, "1")
	last := signed(t, keys, 1, 12)
	register.add(t, checkpoints.Tree{}, signed(t, keys, 1, 3), signed(t, keys, 1, 5), signed(t, keys, 1, 8),
		signed(t, keys, 1, 11), last)
	kept := register.Stamps()
	for _, size := range []uint64{5, 12} {
		if _, err := kept.Add(t.Context(), over(1, size)); err != nil {
			t.Fatal(err)
		}
	}
	covers := func(size, by uint64) {
		t.Helper()
		found, err := kept.Covering(t.Context(), checkpoints.Tree{Epoch: 1, Size: size})
		if err != nil || found.Size != by {
			t.Errorf("size %d is covered by %d, %v", size, found.Size, err)
		}
	}
	covers(8, 12)
	covers(11, 12)
	if err := register.Cross(t.Context(), crossing(t, last.Tree, 10)); err != nil {
		t.Fatal(err)
	}
	covers(3, 5)
	covers(5, 5)
	covers(12, 12)
	for _, size := range []uint64{8, 10, 11} {
		kept.uncovered(t, 1, size)
	}
}

// The checkpoint of what came back is the first one without a time stamp, but the one behind it has waited longer.
func TestWhatWaitsForATimeStampCanBeOfTheEpochBefore(t *testing.T) {
	register := open(t)
	kept := register.Stamps()
	register.with(t, 1, 3, 5, 8)
	if _, err := kept.Add(t.Context(), over(1, 3)); err != nil {
		t.Fatal(err)
	}
	last, err := register.newest(t)
	if err != nil {
		t.Fatal(err)
	}
	if err := register.Cross(t.Context(), crossing(t, last.Tree, 4)); err != nil {
		t.Fatal(err)
	}
	state := kept.state(t)
	if state.Checkpoint.Epoch != 2 || state.Stamp.Size != 3 || !state.Since.Equal(noon.Add(time.Minute)) {
		t.Errorf("%+v", state)
	}
}
