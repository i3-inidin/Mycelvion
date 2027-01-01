package checkpoints_test

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
)

func (s *stage) LockedKeys(context.Context) ([]jose.LockedKey, error) {
	defer s.mu.Unlock()
	if err := s.use("locked"); err != nil {
		return nil, err
	}
	return slices.Clone(s.locked), nil
}

func (s *stage) Confirm(_ context.Context, claims []jose.Claim) (jose.Confirmation, error) {
	defer s.mu.Unlock()
	if err := s.use("confirm"); err != nil {
		return jose.Confirmation{}, err
	}
	place := slices.Index(s.made, string(claims[0].Signature)+string(claims[1].Signature))
	if place < 0 {
		return jose.Confirmation{}, jose.ErrUnconfirmed
	}
	return jose.Confirmation{
		At: time.Now(), Instance: "k18-0", Sequence: uint64(place), Hash: string(wire.SHA256(nil)),
	}, nil
}

// rotate halts the key that signs, or only one of its two parts, and another one takes its place. It returns the keys
// that are locked.
func (s *stage) rotate(t *testing.T, parts ...int) []jose.PublicKey {
	t.Helper()
	if len(parts) == 0 {
		parts = []int{0, 1}
	}
	next := checkpointtest.New(t, "2")
	var gone []jose.PublicKey
	s.set(func() {
		for _, part := range parts {
			key := s.keys.Keys[part]
			gone = append(gone, key)
			s.locked = append(s.locked, jose.LockedKey{PublicKey: key, At: time.Now()})
		}
		left := slices.DeleteFunc(slices.Clone(s.published), func(key jose.PublicKey) bool {
			return slices.ContainsFunc(gone, func(other jose.PublicKey) bool { return other.KeyID == key.KeyID })
		})
		s.keys, s.published = next, slices.Concat(left, next.Keys)
	})
	return gone
}

// eight runs a test with a signer that has signed a tree of eight entries.
func eight(t *testing.T, test func(t *testing.T, of *stage, running *checkpoints.Signer)) {
	t.Helper()
	of := newStage(t)
	of.grow(8)
	run(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.expect(t, running, checkpoints.Ready, []uint64{8}, of.created(8))
		test(t, of, running)
	})
}

func TestANewKeyGoesOnFromACheckpointByALockedOne(t *testing.T) {
	for name, parts := range map[string][]int{
		"both keys": nil, "only the classical one": {0}, "only the post-quantum one": {1},
	} {
		t.Run(name, func(t *testing.T) {
			eight(t, func(t *testing.T, of *stage, running *checkpoints.Signer) {
				gone := of.rotate(t, parts...)
				of.grow(1)
				time.Sleep(later)
				of.grow(1)
				time.Sleep(later)
				of.expect(t, running, checkpoints.Ready, []uint64{8, 9, 10}, of.created(9), of.created(10))
				of.mu.Lock()
				defer of.mu.Unlock()
				if len(of.changes) != 1 {
					t.Fatalf("changes %+v", of.changes)
				}
				change, last := of.changes[0], of.kept[0]
				locked := make([]string, len(gone))
				for index, key := range gone {
					locked[index] = key.KeyID
				}
				if change.Epoch != 1 || change.Size != 8 || change.Root != last.Root || change.LockedAt.IsZero() ||
					!change.Confirmed || change.Record == nil || change.Signed.IsZero() ||
					change.Instance != "k18-0" || change.Hash == "" ||
					!slices.Equal(change.Locked, locked) ||
					!slices.Equal(change.Keys, []string{of.keys.Keys[0].KeyID, of.keys.Keys[1].KeyID}) {
					t.Errorf("change %+v", change)
				}
			})
		})
	}
}

// Nobody calls the checkpoint forged, and nobody goes on from it. When K18 has its journal back, everything goes on.
func TestWithoutARecordInK18NothingIsSigned(t *testing.T) {
	eight(t, func(t *testing.T, of *stage, running *checkpoints.Signer) {
		made := of.made
		of.rotate(t)
		of.set(func() { of.made = nil })
		of.grow(1)
		time.Sleep(later + soon)
		if looks := of.haltedBy(t, running, 1, unconfirmed); looks < 2 {
			t.Errorf("%d looks said that K13 is halted", looks)
		}
		of.set(func() { of.made = made })
		time.Sleep(soon)
		of.expect(t, running, checkpoints.Ready, []uint64{8, 9}, unconfirmed, of.created(9))
	})
}

func TestAsLongAsK18SaysNothingNothingIsConcluded(t *testing.T) {
	for _, operation := range []string{"locked", "confirm", "published"} {
		t.Run(operation, func(t *testing.T) {
			eight(t, func(t *testing.T, of *stage, running *checkpoints.Signer) {
				of.rotate(t)
				of.set(func() { of.down = operation })
				of.grow(1)
				time.Sleep(later + soon)
				of.expect(t, running, checkpoints.Delayed, []uint64{8})
				of.set(func() { of.down = "" })
				time.Sleep(soon)
				of.expect(t, running, checkpoints.Ready, []uint64{8, 9}, of.created(9))
			})
		})
	}
}

// The entry about the change names the time of the lock, and that is written a moment after the halt.
func TestALockThatIsNotWrittenYetIsWaitedFor(t *testing.T) {
	eight(t, func(t *testing.T, of *stage, running *checkpoints.Signer) {
		of.rotate(t)
		of.set(func() { of.locked[1].At = time.Time{} })
		of.grow(1)
		time.Sleep(later)
		of.expect(t, running, checkpoints.Delayed, []uint64{8})
		of.set(func() { of.locked[1].At = time.Now() })
		time.Sleep(soon)
		of.expect(t, running, checkpoints.Ready, []uint64{8, 9}, of.created(9))
	})
}

// A checkpoint by a locked key still shows that a tree is wrong, whoever has signed it.
func TestATreeHasToContainACheckpointByALockedKey(t *testing.T) {
	eight(t, func(t *testing.T, of *stage, running *checkpoints.Signer) {
		of.rotate(t)
		of.set(func() { of.tree, of.made = history("b", 9), nil })
		time.Sleep(later + soon)
		if looks := of.halted(t, running, 1); looks < 2 {
			t.Errorf("%d looks said that K13 is halted", looks)
		}
	})
}

// K18 has come back from a backup that does not know the key of the last checkpoint, and has given its name away.
func TestAnotherKeyWithTheNameOfALostOne(t *testing.T) {
	eight(t, func(t *testing.T, of *stage, running *checkpoints.Signer) {
		namesake := checkpointtest.New(t, "1")
		of.set(func() { of.keys, of.published = namesake, namesake.Keys })
		of.grow(1)
		time.Sleep(later)
		of.haltedBy(t, running, 1, unconfirmed)
	})
}

// The register has a newer checkpoint, and its signatures hold. Together with the log it still does not change what
// this process has signed itself.
func TestANewerCheckpointDoesNotReplaceWhatIsKnown(t *testing.T) {
	eight(t, func(t *testing.T, of *stage, running *checkpoints.Signer) {
		other := history("b", 10)
		newer := of.outside(t, treeOf(1, other, 9)).Signed
		newer.Keys = of.keys.Keys
		of.set(func() { of.tree, of.kept = other, append(of.kept, newer) })
		time.Sleep(later + soon)
		if looks := of.halted(t, running, 2); looks < 2 {
			t.Errorf("%d looks said that K13 is halted", looks)
		}
	})
}

func TestTheRegisterNamesTheKeysOfTheNote(t *testing.T) {
	eight(t, func(t *testing.T, of *stage, running *checkpoints.Signer) {
		of.set(func() { of.kept[0].Keys = checkpointtest.New(t, "1").Keys })
		of.grow(1)
		time.Sleep(later)
		of.halted(t, running, 1)
	})
}

// What was kept outside can only make the signer stricter, so it needs no record of K18.
func TestWhatWasKeptOutsideCountsAlsoWithALockedKey(t *testing.T) {
	of := newStage(t)
	of.grow(8)
	of.known = []checkpoints.Known{of.outside(t, treeOf(1, of.tree, 5))}
	synctest.Test(t, func(t *testing.T) {
		running, end := of.start(t)
		time.Sleep(time.Second)
		of.expect(t, running, checkpoints.Ready, []uint64{5, 8}, of.created(8))
		end()
		of.rotate(t)
		of.set(func() { of.kept = of.kept[1:] })
		running, end = of.start(t)
		time.Sleep(time.Second)
		of.grow(1)
		time.Sleep(later)
		of.expect(t, running, checkpoints.Ready, []uint64{5, 8, 9}, of.created(9))
		end()
	})
}

// Two people confirm the new epoch, so it also begins when K18 has no record. But then the evidence chain says that
// nobody knows who has signed the checkpoints from which it goes on: the last one, and the one about what came back.
func TestANewEpochSaysWhetherK18HasConfirmedWhatItFollows(t *testing.T) {
	for _, isConfirmed := range []bool{true, false} {
		t.Run(strconv.FormatBool(isConfirmed), func(t *testing.T) {
			of := newStage(t)
			after(t, of, func(t *testing.T, running *checkpoints.Signer) {
				of.rotate(t)
				if !isConfirmed {
					of.set(func() { of.made = nil })
				}
				of.restore(t, 10, nil)
				time.Sleep(soon)
				of.expect(t, running, checkpoints.Ready, []uint64{8, 10, 12, 1}, of.createdIn(1, 10), of.created(1))
				of.mu.Lock()
				defer of.mu.Unlock()
				if len(of.changes) != 2 || of.changes[0].Size != 12 || of.changes[1].Size != 8 {
					t.Fatalf("changes %+v", of.changes)
				}
				for _, change := range of.changes {
					if change.Confirmed != isConfirmed || (change.Record != nil) != isConfirmed || change.Epoch != 1 ||
						len(change.Locked) != 2 || len(change.Keys) != 2 || change.Keys[0] != of.keys.Keys[0].KeyID {
						t.Errorf("change %+v", change)
					}
				}
			})
		})
	}
}

func TestNoEpochBeginsBeforeK18HasAnswered(t *testing.T) {
	of := newStage(t)
	after(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.rotate(t)
		of.set(func() { of.down = "confirm" })
		of.restore(t, 10, nil)
		time.Sleep(3 * soon)
		of.expect(t, running, checkpoints.Delayed, []uint64{8, 12})
		of.set(func() { of.down = "" })
		time.Sleep(soon)
		of.expect(t, running, checkpoints.Ready, []uint64{8, 10, 12, 1}, of.createdIn(1, 10), of.created(1))
	})
}

// K18 does not even know that a key was locked. Nobody can say then what is genuine, and an epoch does not help.
func TestNoEpochFollowsACheckpointByAKeyThatNobodyKnows(t *testing.T) {
	of := newStage(t)
	after(t, of, func(t *testing.T, running *checkpoints.Signer) {
		of.rotate(t)
		of.set(func() { of.locked = nil })
		of.restore(t, 10, nil)
		time.Sleep(3 * soon)
		of.haltedBy(t, running, 2, unconfirmed)
	})
}
