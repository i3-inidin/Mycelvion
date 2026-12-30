package ledger_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/tokens"
)

const (
	signingKey = "k19.action-token/main@4"
	epoch      = 7
)

// noon is the time of every test.
var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// payment is what the tokens are for.
var payment = wire.SHA256([]byte("payment"))

// ask returns a token that a request asks for, valid for a minute from noon.
func ask(plan wire.ID, attempt int, key string) ledger.Token {
	return ledger.Token{
		Basis: revocations.Basis{Seen: 1, Authorized: noon, SignedIn: noon},
		Claims: tokens.Claims{
			ID: wire.NewID(), Step: callctx.Step{Plan: plan, Number: 1, Attempt: attempt}, Parameters: payment,
			Epoch: epoch, Expires: noon.Unix() + 60,
		},
		Request: wire.SHA256([]byte(key)), Content: wire.SHA256([]byte("content of " + key)), State: ledger.Reserved,
	}
}

// left returns such a token after it has left K19.
func left(t *testing.T, plan wire.ID, attempt int, key string) ledger.Token {
	t.Helper()
	gone, err := ask(plan, attempt, key).Signed(signingKey).Leave(epoch, nil, noon)
	if err != nil {
		t.Fatal(err)
	}
	return gone
}

func TestAnAttemptGetsOneTokenThatLeaves(t *testing.T) {
	plan, late := wire.NewID(), noon.Add(time.Minute)
	first := left(t, plan, 1, "a")
	used, err := first.Use(payment, noon)
	if err != nil {
		t.Fatal(err)
	}
	for name, each := range map[string]struct {
		others []ledger.Token
		now    time.Time
		wanted error
	}{
		"nothing yet":                     {nil, noon, nil},
		"one that can be used":            {[]ledger.Token{first}, noon, ledger.ErrStepTaken},
		"one that was used":               {[]ledger.Token{used}, noon, ledger.ErrStepTaken},
		"one that has expired":            {[]ledger.Token{first}, late, ledger.ErrStepTaken},
		"one that was revoked":            {[]ledger.Token{first.End(revocations.Halt)}, noon, ledger.ErrStepTaken},
		"one that never left":             {[]ledger.Token{ask(plan, 1, "a")}, noon, nil},
		"one of the second attempt":       {[]ledger.Token{ask(plan, 2, "b")}, noon, ledger.ErrStepTaken},
		"one that was revoked in between": {[]ledger.Token{ask(plan, 1, "a").End(revocations.Halt)}, noon, nil},
	} {
		if _, err := ledger.Admit(ask(plan, 1, "new"), each.others, each.now); !errors.Is(err, each.wanted) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestATokenThatNeverLeftMakesRoom(t *testing.T) {
	plan := wire.NewID()
	stuck := ask(plan, 1, "a")
	made, err := ledger.Admit(ask(plan, 1, "b"), []ledger.Token{stuck}, noon)
	if err != nil || made.Known || len(made.Replaced) != 1 || made.Replaced[0].Claims.ID != stuck.Claims.ID {
		t.Fatalf("%+v, %v", made, err)
	}
	ended := stuck.End(revocations.Replaced).Signed(signingKey)
	if _, err := ended.Leave(epoch, nil, noon); !errors.Is(err, ledger.ErrOver) {
		t.Errorf("the replaced token leaves: %v", err)
	}
}

func TestTheSecondAttemptWaitsForTheTokenOfTheFirst(t *testing.T) {
	plan := wire.NewID()
	first := left(t, plan, 1, "a")
	used, err := first.Use(payment, noon)
	if err != nil {
		t.Fatal(err)
	}
	for name, each := range map[string]struct {
		first  ledger.Token
		now    time.Time
		wanted error
	}{
		"can still be used": {first, noon.Add(59 * time.Second), ledger.ErrUnresolved},
		"has expired":       {first, noon.Add(time.Minute), nil},
		"was used":          {used, noon, nil},
		"was withdrawn":     {first.End(revocations.Withdrawn), noon, nil},
	} {
		_, err := ledger.Admit(ask(plan, 2, "b"), []ledger.Token{each.first}, each.now)
		if !errors.Is(err, each.wanted) {
			t.Errorf("the first token %s: %v", name, err)
		}
	}
}

func TestTheSameRequestGoesOnWithItsToken(t *testing.T) {
	plan := wire.NewID()
	first := left(t, plan, 1, "a")
	again := ask(plan, 1, "a")
	made, err := ledger.Admit(again, []ledger.Token{first}, noon)
	if err != nil || !made.Known || made.Token.Claims.ID != first.Claims.ID {
		t.Fatalf("%+v, %v", made, err)
	}
	if _, err := ledger.Admit(again, []ledger.Token{first}, noon.Add(time.Minute)); !errors.Is(err, ledger.ErrExpired) {
		t.Errorf("after its time: %v", err)
	}
	again.Content = payment
	if _, err := ledger.Admit(again, []ledger.Token{first}, noon); !errors.Is(err, ledger.ErrOtherRequest) {
		t.Errorf("with another content: %v", err)
	}
}

func TestNothingLeavesAfterARevocationThatReachesIt(t *testing.T) {
	token := ask(wire.NewID(), 1, "a").Signed(signingKey)
	before, since := revocations.Revocation{Number: 1}, revocations.Revocation{Number: 2}
	if _, err := token.Leave(epoch, []revocations.Revocation{before}, noon); err != nil {
		t.Errorf("a revocation from before the request: %v", err)
	}
	if _, err := token.Leave(epoch, []revocations.Revocation{before, since}, noon); !errors.Is(err, ledger.ErrOver) {
		t.Errorf("a revocation since the request: %v", err)
	}
	if _, err := token.Leave(epoch+1, nil, noon); !errors.Is(err, ledger.ErrOver) {
		t.Errorf("a new epoch: %v", err)
	}
	if _, err := token.Leave(epoch, nil, noon.Add(time.Minute)); !errors.Is(err, ledger.ErrExpired) {
		t.Errorf("after its time: %v", err)
	}
	if _, err := ask(wire.NewID(), 1, "b").Leave(epoch, nil, noon); err == nil {
		t.Error("a token leaves that nobody has signed")
	}
}

func TestASignedTokenIsReachedByItsKey(t *testing.T) {
	signed := ask(wire.NewID(), 1, "a").Signed(signingKey).Signed(signingKey)
	wanted := []revocations.Reach{{Scope: revocations.Key, Target: signingKey}}
	if signed.Key != signingKey || !slices.Equal(signed.Reaches, wanted) {
		t.Errorf("key %s, reached by %v", signed.Key, signed.Reaches)
	}
}

func TestATokenIsUsedOnceForItsParameters(t *testing.T) {
	token := left(t, wire.NewID(), 1, "a")
	if _, err := ask(wire.NewID(), 1, "b").Use(payment, noon); !errors.Is(err, ledger.ErrOver) {
		t.Errorf("a token that never left: %v", err)
	}
	same, err := token.Use(wire.SHA256([]byte("other")), noon)
	if !errors.Is(err, ledger.ErrMismatch) || same.State != ledger.Reserved {
		t.Errorf("other parameters: %s, %v", same.State, err)
	}
	if _, err := token.Use(payment, noon.Add(time.Minute)); !errors.Is(err, ledger.ErrExpired) {
		t.Errorf("after its time: %v", err)
	}
	used, err := token.Use(payment, noon)
	if err != nil || used.State != ledger.Consumed {
		t.Fatalf("%s, %v", used.State, err)
	}
	if _, err := used.Use(payment, noon); !errors.Is(err, ledger.ErrOver) || errors.Is(err, ledger.ErrExpired) {
		t.Errorf("a second time: %v", err)
	}
	if ended := used.End(revocations.Halt); ended.State != ledger.Consumed || ended.Reason != "" {
		t.Errorf("a used token becomes %s because of %s", ended.State, ended.Reason)
	}
}

func TestAnEpochIsHigherThanAllBefore(t *testing.T) {
	for _, each := range []struct{ known, proven, wanted int64 }{
		{0, 0, noon.Unix()},
		{noon.Unix() - 1, 0, noon.Unix()},
		{noon.Unix(), 0, noon.Unix() + 1},
		{5, noon.Unix() + 100, noon.Unix() + 101},
	} {
		if next := ledger.NextEpoch(each.known, each.proven, noon); next != each.wanted {
			t.Errorf("after %d and %d comes %d", each.known, each.proven, next)
		}
	}
}
