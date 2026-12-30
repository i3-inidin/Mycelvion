package postgres_test

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

// halt returns a revocation by K14.
func halt(scope revocations.Scope, target string) revocations.Revocation {
	return revocations.Revocation{
		Reach: revocations.Reach{Scope: scope, Target: target}, Reason: revocations.Halt,
	}
}

// revoke takes a revocation into the ledger and returns how many tokens have ended.
func (s *stage) revoke(taken revocations.Revocation) int {
	s.t.Helper()
	count, err := s.instances[1].Revoke(s.t.Context(), taken)
	if err != nil {
		s.t.Fatal(err)
	}
	return count
}

func TestARevocationEndsTheOpenTokensItReaches(t *testing.T) {
	made := open(t)
	first, second := made.issued(wire.NewID(), 1, "a"), made.issued(wire.NewID(), 1, "b")
	used, expired := made.issued(wire.NewID(), 1, "c"), made.issued(wire.NewID(), 1, "d")
	if _, err := made.instances[0].Use(t.Context(), used.Claims.ID, payment); err != nil {
		t.Fatal(err)
	}
	made.execute("UPDATE token SET expires = $2 WHERE id = $1", string(expired.Claims.ID), made.now())
	if count := made.revoke(halt(revocations.Area, "sales")); count != 0 {
		t.Errorf("%d tokens of another area have ended", count)
	}
	if count := made.revoke(halt(revocations.Task, string(first.Run))); count != 1 {
		t.Errorf("%d tokens of the run have ended", count)
	}
	if count := made.revoke(halt(revocations.Tool, "erp-payments")); count != 1 {
		t.Errorf("%d more tokens of the tool have ended", count)
	}
	for name, each := range map[string]struct {
		id     wire.ID
		state  ledger.State
		reason revocations.Reason
	}{
		"the one of the run":  {first.Claims.ID, ledger.Invalid, revocations.Halt},
		"the one of the tool": {second.Claims.ID, ledger.Invalid, revocations.Halt},
		"the used one":        {used.Claims.ID, ledger.Consumed, ""},
		"the expired one":     {expired.Claims.ID, ledger.Reserved, ""},
	} {
		found, err := made.instances[0].Find(t.Context(), each.id)
		if err != nil || found.State != each.state || found.Reason != each.reason {
			t.Errorf("%s is %s because of %q, %v", name, found.State, found.Reason, err)
		}
	}
	_, err := made.instances[0].Use(t.Context(), first.Claims.ID, payment)
	if !errors.Is(err, ledger.ErrOver) {
		t.Errorf("a revoked token: %v", err)
	}
	if told := made.count("SELECT count(*) FROM outbox WHERE kind = 'revoked'"); told != 2 {
		t.Errorf("others hear of %d revocations", told)
	}
}

func TestVerifiersGetTheRevokedTokensUntilTheyExpire(t *testing.T) {
	made := open(t)
	made.execute("UPDATE ledger SET epoch = 7")
	first, second := made.issued(wire.NewID(), 1, "a"), made.issued(wire.NewID(), 1, "b")
	made.issued(wire.NewID(), 1, "c")
	inside, err := made.instances[0].Reserve(t.Context(), made.wish(wire.NewID(), 1, "d"))
	if err != nil {
		t.Fatal(err)
	}
	for _, each := range []ledger.Token{first, second, inside} {
		made.revoke(halt(revocations.Token, string(each.Claims.ID)))
	}
	wanted := []wire.ID{first.Claims.ID, second.Claims.ID}
	slices.Sort(wanted)
	epoch, revoked, err := made.instances[0].Revoked(t.Context())
	if err != nil || epoch != 7 || !slices.Equal(revoked, wanted) {
		t.Errorf("epoch %d, %v instead of %v, %v", epoch, revoked, wanted, err)
	}
	made.wait(time.Minute)
	if _, revoked, err = made.instances[0].Revoked(t.Context()); err != nil || len(revoked) != 0 {
		t.Errorf("after they have expired: %v, %v", revoked, err)
	}
}

func TestARequestUnderWayFindsWhatCameSinceItBegan(t *testing.T) {
	made := open(t)
	area := revocations.Reach{Scope: revocations.Area, Target: "finance"}
	for name, each := range map[string]struct {
		taken  revocations.Revocation
		wanted error
	}{
		"a halt": {revocations.Revocation{Reach: area, Reason: revocations.Halt}, ledger.ErrOver},
		"a cut-off before the access token": {
			revocations.Revocation{Reach: area, Reason: revocations.IdentityRevoked, Before: made.now()}, nil,
		},
		"a cut-off after the access token": {
			revocations.Revocation{
				Reach: area, Reason: revocations.IdentityRevoked, Before: made.now().Add(time.Second),
			}, ledger.ErrOver,
		},
		"a locked key": {
			revocations.Revocation{
				Reach:  revocations.Reach{Scope: revocations.Key, Target: signingKey},
				Reason: revocations.KeyLocked, Before: revocations.Forever,
			}, ledger.ErrOver,
		},
	} {
		wish := made.wish(wire.NewID(), 1, name)
		made.revoke(each.taken)
		reserved, err := made.instances[0].Reserve(t.Context(), wish)
		if err != nil {
			t.Fatal(err)
		}
		_, err = made.instances[0].Leave(t.Context(), reserved.Claims.ID, signingKey)
		if !errors.Is(err, each.wanted) {
			t.Errorf("%s: %v", name, err)
		}
		made.execute("DELETE FROM revocation")
	}
}

func TestTheSameEventCountsOnce(t *testing.T) {
	made := open(t)
	taken := halt(revocations.Installation, "")
	taken.Event = wire.NewID()
	made.issued(wire.NewID(), 1, "a")
	if count := made.revoke(taken); count != 1 {
		t.Errorf("%d tokens have ended", count)
	}
	made.issued(wire.NewID(), 1, "b")
	if count := made.revoke(taken); count != 0 {
		t.Errorf("the same event ends %d more tokens", count)
	}
}

// A token leaves or is revoked at the same moment, on different instances. Whatever comes first, no
// token stays open after the revocation has its answer.
func TestNoTokenSlipsThroughARevocation(t *testing.T) {
	made := open(t)
	var left atomic.Int32
	for range 40 {
		plan := wire.NewID()
		wish := made.wish(plan, 1, string(plan))
		together(2, func(index int) {
			if index == 1 {
				made.revoke(halt(revocations.Plan, string(plan)))
				return
			}
			_, err := made.instances[0].Reserve(t.Context(), wish)
			if err == nil {
				_, err = made.instances[0].Leave(t.Context(), wish.Claims.ID, signingKey)
			}
			if err == nil {
				left.Add(1)
			} else if !errors.Is(err, ledger.ErrOver) {
				t.Error(err)
			}
		})
	}
	if open := made.count("SELECT count(*) FROM token WHERE state = 'reserved' AND has_left"); open != 0 {
		t.Errorf("%d of %d tokens that left can still be used", open, left.Load())
	}
}
