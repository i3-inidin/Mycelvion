package checkpoint_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

// past is what K18 says about locked keys.
type past struct {
	locked []jose.LockedKey
	// failure is the answer to every question, if there is one.
	failure error
	claims  []jose.Claim
	asked   int
}

func (p *past) LockedKeys(context.Context) ([]jose.LockedKey, error) {
	p.asked++
	return p.locked, p.failure
}

func (p *past) Confirm(_ context.Context, claims []jose.Claim) (jose.Confirmation, error) {
	p.claims = claims
	return jose.Confirmation{Sequence: 7}, p.failure
}

// lock returns keys as K18 lists them after a halt.
func lock(keys ...jose.PublicKey) []jose.LockedKey {
	locked := make([]jose.LockedKey, len(keys))
	for index, key := range keys {
		locked[index] = jose.LockedKey{PublicKey: key, At: time.Now()}
	}
	return locked
}

func TestACheckpointByALockedKeySaysSo(t *testing.T) {
	old, current := checkpointtest.New(t, "1"), checkpointtest.New(t, "2")
	signed := old.Note(t, tree)
	for name, test := range map[string]struct {
		published []jose.PublicKey
		locked    []jose.LockedKey
		count     int
	}{
		"both are locked":             {current.Keys, lock(old.Keys...), 2},
		"one of them is locked":       {[]jose.PublicKey{old.Keys[0], current.Keys[1]}, lock(old.Keys[1]), 1},
		"none is locked":              {old.Keys, lock(current.Keys...), 0},
		"published as well as locked": {old.Keys, lock(old.Keys...), 2},
	} {
		of := &past{locked: test.locked}
		opened, err := checkpoint.OpenAmong(signed, origin, test.published, test.locked)
		if err != nil || opened.Checkpoint != tree || len(opened.By) != 2 || len(opened.Locked) != test.count {
			t.Errorf("%s: %+v, %v", name, opened, err)
			continue
		}
		if confirmed, err := opened.Confirm(t.Context(), of); err != nil || confirmed.Sequence != 7 {
			t.Errorf("%s: %+v, %v", name, confirmed, err)
		}
		for index, claim := range of.claims {
			if claim.Key.KeyID != old.Keys[index].KeyID || claim.Key.Verify(claim.Message, claim.Signature) != nil {
				t.Errorf("%s: signature %d is said to be by %s", name, index, claim.Key.KeyID)
			}
		}
	}
}

func TestWhatNobodyConfirmsIsNoForgery(t *testing.T) {
	old, current := checkpointtest.New(t, "1"), checkpointtest.New(t, "2")
	signed := old.Note(t, tree)
	published := checkpointtest.Publish(t, current.Keys...).Check
	_, err := checkpoint.OpenPast(t.Context(), published, &past{}, signed, origin)
	if !errors.Is(err, jose.ErrUnconfirmed) || errors.Is(err, checkpoint.ErrInvalid) {
		t.Errorf("a key that K18 does not know: %v", err)
	}
	of := &past{locked: lock(old.Keys...)}
	opened, err := checkpoint.OpenPast(t.Context(), published, of, signed, origin)
	if err != nil || len(opened.Locked) != 2 {
		t.Fatalf("%+v, %v", opened, err)
	}
	of.failure = jose.ErrUnconfirmed
	if _, err := opened.Confirm(t.Context(), of); !errors.Is(err, jose.ErrUnconfirmed) {
		t.Errorf("without a record: %v", err)
	}
	of.failure = jose.ErrNoKeys
	_, err = checkpoint.OpenPast(t.Context(), published, of, signed, origin)
	if !errors.Is(err, jose.ErrNoKeys) || errors.Is(err, jose.ErrUnconfirmed) {
		t.Errorf("without an answer: %v", err)
	}
}

// A locked key helps nobody whose note does not hold.
func TestAChangedNoteIsInvalidAlsoWithALockedKey(t *testing.T) {
	old, other := checkpointtest.New(t, "1"), checkpointtest.New(t, "1")
	signed := old.Note(t, tree)
	signed[slices.Index(signed, '\n')+1]++ // the first digit of the size
	of := &past{locked: lock(old.Keys...)}
	_, err := checkpoint.OpenPast(t.Context(), checkpointtest.Publish(t, other.Keys...).Check, of, signed, origin)
	if !errors.Is(err, checkpoint.ErrInvalid) || errors.Is(err, jose.ErrUnconfirmed) {
		t.Errorf("another size: %v", err)
	}
}

func TestNobodyAsksAboutTheKeysOfAUsualCheckpoint(t *testing.T) {
	signer, of := checkpointtest.New(t, "1"), &past{}
	published := checkpointtest.Publish(t, signer.Keys...).Check
	opened, err := checkpoint.OpenPast(t.Context(), published, of, signer.Note(t, tree), origin)
	if err != nil || opened.Checkpoint != tree || len(opened.Locked) != 0 || of.asked != 0 {
		t.Errorf("%+v, %v after %d questions", opened, err, of.asked)
	}
}
