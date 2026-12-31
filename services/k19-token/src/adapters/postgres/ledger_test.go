package postgres_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
)

func TestTheLedgerKeepsATokenThroughItsLife(t *testing.T) {
	made := open(t)
	wish := made.wish(wire.NewID(), 1, "a")
	expect := func(step string, wanted ledger.Token) {
		t.Helper()
		found, err := made.instances[1].Find(t.Context(), wish.Claims.ID)
		if err != nil {
			t.Fatal(err)
		}
		// Times come back in the zone of the machine.
		found.Authorized, found.SignedIn = found.Authorized.UTC(), found.SignedIn.UTC()
		got, errGot := json.Marshal(found)
		text, errText := json.Marshal(wanted)
		if err := errors.Join(errGot, errText); err != nil || string(got) != string(text) {
			t.Errorf("%s:\n%s\ninstead of\n%s\n%v", step, got, text, err)
		}
	}
	reserved, err := made.instances[0].Reserve(t.Context(), wish)
	if err != nil {
		t.Fatal(err)
	}
	expect("reserved", reserved)
	gone, err := made.instances[0].Leave(t.Context(), wish.Claims.ID, signingKey)
	if err != nil {
		t.Fatal(err)
	}
	if !gone.Left || gone.Key != signingKey {
		t.Errorf("a token that has left: %+v", gone)
	}
	expect("left", gone)
	used, err := made.instances[0].Use(t.Context(), wish.Claims.ID, payment)
	if err != nil {
		t.Fatal(err)
	}
	expect("used", used)
	if used.State != ledger.Consumed || made.proven("used", wish.Claims.ID) != 1 {
		t.Errorf("a used token is %s", used.State)
	}
	if _, err := made.instances[0].Find(t.Context(), wire.NewID()); !errors.Is(err, ledger.ErrUnknown) {
		t.Errorf("an unknown token: %v", err)
	}
}

func TestOneOfManyUsesAtOnceSucceeds(t *testing.T) {
	made := open(t)
	for range 10 {
		token := made.issued(wire.NewID(), 1, string(wire.NewID()))
		var succeeded atomic.Int32
		together(8, func(index int) {
			_, err := made.instances[index%2].Use(t.Context(), token.Claims.ID, payment)
			switch {
			case err == nil:
				succeeded.Add(1)
			case !errors.Is(err, ledger.ErrOver):
				t.Error(err)
			}
		})
		if count := succeeded.Load(); count != 1 || made.proven("used", token.Claims.ID) != 1 {
			t.Errorf("%d uses succeeded, %d are proven", count, made.proven("used", token.Claims.ID))
		}
	}
}

func TestOneOfManyRequestsAtOnceGetsTheAttempt(t *testing.T) {
	made := open(t)
	for range 10 {
		plan := wire.NewID()
		wishes := make([]ledger.Token, 8)
		for index := range wishes {
			wishes[index] = made.wish(plan, 1, fmt.Sprint(plan, index))
		}
		var left atomic.Int32
		together(len(wishes), func(index int) {
			at := made.instances[index%2]
			_, err := at.Reserve(t.Context(), wishes[index])
			if err == nil {
				_, err = at.Leave(t.Context(), wishes[index].Claims.ID, signingKey)
			}
			switch {
			case err == nil:
				left.Add(1)
			case !errors.Is(err, ledger.ErrOver) && !errors.Is(err, ledger.ErrStepTaken):
				t.Error(err)
			}
		})
		if left.Load() != 1 {
			t.Errorf("%d tokens of one attempt have left", left.Load())
		}
	}
	replaced := made.count("SELECT count(*) FROM token WHERE reason = 'replaced'")
	if proven := made.count("SELECT count(*) FROM outbox WHERE kind = 'replaced'"); proven != replaced {
		t.Errorf("%d tokens were replaced, %d are proven", replaced, proven)
	}
}

func TestOneRequestAtOnceGetsOneToken(t *testing.T) {
	made := open(t)
	plan := wire.NewID()
	first, second := made.wish(plan, 1, "a"), made.wish(plan, 1, "a")
	var got [2]ledger.Token
	together(2, func(index int) {
		var err error
		wish := []ledger.Token{first, second}[index]
		if got[index], err = made.instances[index].Reserve(t.Context(), wish); err != nil {
			t.Error(err)
		}
	})
	if got[0].Claims.ID != got[1].Claims.ID {
		t.Errorf("one request got %s and %s", got[0].Claims.ID, got[1].Claims.ID)
	}
}

func TestAKeyBelongsToOneRequest(t *testing.T) {
	made := open(t)
	for range 10 {
		key := string(wire.NewID())
		wishes := []ledger.Token{made.wish(wire.NewID(), 1, key), made.wish(wire.NewID(), 1, key)}
		wishes[1].Content = wire.SHA256([]byte("something else"))
		var reserved atomic.Int32
		together(2, func(index int) {
			_, err := made.instances[index].Reserve(t.Context(), wishes[index])
			if err == nil {
				reserved.Add(1)
			} else if !errors.Is(err, ledger.ErrOtherRequest) {
				t.Error(err)
			}
		})
		if reserved.Load() != 1 {
			t.Errorf("%d requests with one key got a token", reserved.Load())
		}
	}
}

func TestNothingChangesWithoutItsProof(t *testing.T) {
	made := open(t)
	plan, refusal := wire.NewID(), errors.New("no journal")
	token, stuck := made.issued(plan, 1, "a"), made.wish(wire.NewID(), 1, "b")
	if _, err := made.instances[0].Reserve(t.Context(), stuck); err != nil {
		t.Fatal(err)
	}
	made.breaks(refusal)
	if _, err := made.instances[0].Use(t.Context(), token.Claims.ID, payment); !errors.Is(err, refusal) {
		t.Errorf("use: %v", err)
	}
	next := made.wish(stuck.Claims.Step.Plan, 1, "c")
	if _, err := made.instances[0].Reserve(t.Context(), next); !errors.Is(err, refusal) {
		t.Errorf("replace: %v", err)
	}
	made.breaks(nil)
	if _, err := made.instances[0].Use(t.Context(), token.Claims.ID, payment); err != nil {
		t.Errorf("use after the journal is back: %v", err)
	}
	if _, err := made.instances[0].Leave(t.Context(), stuck.Claims.ID, signingKey); err != nil {
		t.Errorf("a token that was not replaced: %v", err)
	}
}

func TestANewEpochStopsRequestsUnderWay(t *testing.T) {
	made := open(t)
	early, late := made.wish(wire.NewID(), 1, "a"), made.wish(wire.NewID(), 1, "b")
	if _, err := made.instances[0].Reserve(t.Context(), early); err != nil {
		t.Fatal(err)
	}
	made.execute("UPDATE ledger SET epoch = epoch + 1")
	if _, err := made.instances[0].Leave(t.Context(), early.Claims.ID, signingKey); !errors.Is(err, ledger.ErrOver) {
		t.Errorf("a token of the epoch before leaves: %v", err)
	}
	if _, err := made.instances[0].Reserve(t.Context(), late); !errors.Is(err, ledger.ErrOver) {
		t.Errorf("a token of the epoch before enters: %v", err)
	}
}

// Connections break at any moment while two instances use the same tokens again and again. A use whose
// answer is lost may have happened, but no token ever gives two of them a yes.
func TestNoTokenIsUsedTwiceWhileConnectionsBreak(t *testing.T) {
	made := open(t)
	issued := make([]ledger.Token, 30)
	for index := range issued {
		issued[index] = made.issued(wire.NewID(), 1, string(wire.NewID()))
	}
	succeeded, broken := make([]atomic.Int32, len(issued)), atomic.Int32{}
	end := made.breakConnections()
	together(6*len(issued), func(index int) {
		token := index % len(issued)
		for range 5 {
			_, err := made.instances[index/len(issued)%2].Use(t.Context(), issued[token].Claims.ID, payment)
			if failure, failed := problem.As(err); failed && failure.HasReason("unavailable.provider") {
				broken.Add(1)
				continue
			}
			if err == nil {
				succeeded[token].Add(1)
			} else if !errors.Is(err, ledger.ErrOver) {
				t.Error(err)
			}
		}
	})
	end()
	total := 0
	for token := range issued {
		count, proven := int(succeeded[token].Load()), made.proven("used", issued[token].Claims.ID)
		if count > proven || proven > 1 {
			t.Errorf("token %d: %d uses got a yes, %d are proven", token, count, proven)
		}
		total += count
	}
	if total == 0 || broken.Load() == 0 {
		t.Errorf("%d uses got a yes and %d connections broke, so the test shows nothing", total, broken.Load())
	}
}
