// New epochs of the ledger.

package postgres_test

import (
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/epochs"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

// begin asks for a new epoch and returns the one that counts then.
func (s *stage) begin(lost epochs.Loss, event wire.ID) (settled bool, epoch int64) {
	s.t.Helper()
	settled, err := s.instances[0].Begin(s.t.Context(), lost, event)
	if err != nil {
		s.t.Fatal(err)
	}
	at, err := s.instances[1].Position(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	return settled, at.Epoch
}

func TestAnEventBeginsOneEpoch(t *testing.T) {
	made, event := open(t), wire.NewID()
	settled, first := made.begin(epochs.Loss{}, event)
	if !settled || first != made.now().Unix() {
		t.Errorf("the first epoch: %v, %d", settled, first)
	}
	if settled, epoch := made.begin(epochs.Loss{Compared: first}, event); !settled || epoch != first {
		t.Errorf("the same event once more: %v, epoch %d after %d", settled, epoch, first)
	}
	settled, second := made.begin(epochs.Loss{Compared: first, Needed: true}, event)
	if !settled || second != first+1 {
		t.Errorf("the same event, but something is lost: %v, epoch %d after %d", settled, second, first)
	}
	if settled, epoch := made.begin(epochs.Loss{Compared: first}, wire.NewID()); settled || epoch != second {
		t.Errorf("compared with an earlier epoch: %v, epoch %d after %d", settled, epoch, second)
	}
}

func TestInstancesThatStartTogetherBeginOneEpoch(t *testing.T) {
	made := open(t)
	together(2, func(index int) {
		if _, err := epochs.NewKeeper(made.instances[index], made, made.now).Check(t.Context()); err != nil {
			t.Error(err)
		}
	})
	if begun := made.count("SELECT count(*) FROM revocation"); begun != 1 {
		t.Errorf("%d epochs have begun", begun)
	}
}

func TestANewEpochEndsWhatCameBeforeIt(t *testing.T) {
	made := open(t)
	made.issued(wire.NewID(), 1, "a")
	expired := made.wish(wire.NewID(), 1, "b")
	expired.Claims.Expires = made.now().Unix()
	if _, err := made.instances[0].Reserve(t.Context(), expired); err != nil {
		t.Fatal(err)
	}
	before := made.now()
	made.wait(time.Second)
	made.begin(epochs.Loss{}, "")
	if told := made.count("SELECT count(*) FROM outbox WHERE content = 'installation: 1 1'"); told != 1 {
		t.Errorf("others hear of %d revocations with one token", told)
	}
	if open := made.count("SELECT count(*) FROM token WHERE state = 'reserved'"); open != 0 {
		t.Errorf("%d tokens are left", open)
	}
	// A revocation of the person behind it may be lost, so its access token does not count any more.
	late := made.wish(wire.NewID(), 1, "c")
	late.Authorized = before
	if _, err := made.instances[0].Reserve(t.Context(), late); err != nil {
		t.Fatal(err)
	}
	if _, err := made.instances[0].Leave(t.Context(), late.Claims.ID, signingKey); !errors.Is(err, ledger.ErrOver) {
		t.Errorf("a token for an access token from before: %v", err)
	}
}

func TestLostTokensComeBackAsTheyAreProven(t *testing.T) {
	made := open(t)
	plan, end := wire.NewID(), wire.At(made.now().Add(time.Minute))
	replaced := epochs.Issued{ID: wire.NewID(), Plan: plan, Step: 1, Attempt: 1, Epoch: 7, Expires: end}
	left, used := replaced, replaced
	left.ID, used.ID, used.Step = wire.NewID(), wire.NewID(), 2
	made.begin(epochs.Loss{
		Needed: true, Epoch: 7, Revision: 4, Issued: []epochs.Issued{replaced, left, used}, Used: []wire.ID{used.ID},
	}, "")
	for name, each := range map[string]struct {
		id     wire.ID
		state  ledger.State
		reason revocations.Reason
		left   bool
	}{
		"one that was replaced": {replaced.ID, ledger.Invalid, revocations.Restore, false},
		"one that has left":     {left.ID, ledger.Invalid, revocations.Restore, true},
		"one that was used":     {used.ID, ledger.Consumed, "", true},
	} {
		found, err := made.instances[0].Find(t.Context(), each.id)
		if err != nil {
			t.Fatal(err)
		}
		if found.State != each.state || found.Reason != each.reason || found.Left != each.left {
			t.Errorf("%s is %s because of %q, left: %v", name, found.State, found.Reason, found.Left)
		}
		if found.Claims.Epoch != 7 || !found.Claims.End().Equal(end.Time) || found.Claims.Step.Plan != plan {
			t.Errorf("%s says %+v", name, found.Claims)
		}
	}
	if told := made.count("SELECT count(*) FROM outbox WHERE content = 'installation: 5 2'"); told != 1 {
		t.Errorf("others hear of %d revocations with two tokens", told)
	}
}
