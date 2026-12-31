package postgres_test

import (
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
)

func TestTheSameRequestGetsTheSameAnswer(t *testing.T) {
	made, plan := open(t), wire.NewID()
	decided := made.allowed(made.begin(made.wish(plan, "one")))
	made.end(decided, nil)
	again, err := made.instances[1].Begin(t.Context(), made.wish(plan, "one"))
	if err != nil {
		t.Fatal(err)
	}
	same(t, again, decided)
	// Whoever asks for the declaration later does not get the token, and nobody finds it in the database.
	found, err := made.instances[0].Declaration(t.Context(), decided.ID)
	if err != nil {
		t.Fatal(err)
	}
	made.wait(2 * time.Minute)
	late, err := made.instances[0].Begin(t.Context(), made.wish(plan, "one"))
	if err != nil {
		t.Fatal(err)
	}
	decided.Token.Text = ""
	same(t, found, decided)
	same(t, late, decided)
	if count := made.count("SELECT count(*) FROM declaration WHERE token::text LIKE '%signed%'"); count != 0 {
		t.Error("the action token stands in the database")
	}
	if _, err := made.instances[0].Declaration(t.Context(), wire.NewID()); !errors.Is(err, declaration.ErrUnknown) {
		t.Errorf("an unknown declaration: %v", err)
	}
}

func TestOneOfManyAtOnceBegins(t *testing.T) {
	made := open(t)
	for name, key := range map[string]func(index int) string{
		"requests of their own": func(index int) string { return fmt.Sprint("own ", index) },
		"the same request":      func(int) string { return "same" },
	} {
		t.Run(name, func(t *testing.T) {
			plan := wire.NewID()
			var begun atomic.Pointer[declaration.Declaration]
			together(8, func(index int) {
				found, err := made.instances[index%2].Begin(t.Context(), made.wish(plan, key(index)))
				switch {
				case err == nil && !begun.CompareAndSwap(nil, &found):
					t.Error("a second one has begun")
				case err != nil && !errors.Is(err, declaration.ErrBusy):
					t.Error(err)
				}
			})
			if begun.Load() == nil {
				t.Fatal("nobody has begun")
			}
			made.end(made.allowed(*begun.Load()), nil)
			_, err := made.instances[0].Begin(t.Context(), made.wish(plan, "late"))
			if !errors.Is(err, declaration.ErrStepUsed) {
				t.Errorf("after the action token: %v", err)
			}
		})
	}
}

func TestAnInterruptedDecisionGoesOnInANewRound(t *testing.T) {
	made, plan := open(t), wire.NewID()
	first := made.begin(made.wish(plan, "one"))
	made.wait(10 * time.Second)
	second, err := made.instances[1].Begin(t.Context(), made.wish(plan, "one"))
	if err != nil || second.ID != first.ID || second.Round != 2 || !second.Until.After(first.Until) {
		t.Fatalf("%+v, %v", second, err)
	}
	if err := made.instances[0].End(t.Context(), made.allowed(first), nil); !errors.Is(err, declaration.ErrOvertaken) {
		t.Errorf("the first round still counts: %v", err)
	}
	// Whoever fails lets go at once.
	if err := made.instances[1].Stop(t.Context(), second); err != nil {
		t.Fatal(err)
	}
	third := made.begin(made.wish(plan, "one"))
	if third.Round != 3 {
		t.Errorf("round %d", third.Round)
	}
	made.end(made.allowed(third), nil)
}

func TestADecisionThatComesTooLateDoesNotCount(t *testing.T) {
	made, plan := open(t), wire.NewID()
	late := made.allowed(made.begin(made.wish(plan, "one")))
	made.wait(10 * time.Second)
	next := made.begin(made.wish(plan, "two"))
	if err := made.instances[0].End(t.Context(), late, nil); !errors.Is(err, declaration.ErrOvertaken) {
		t.Errorf("%v", err)
	}
	made.end(made.allowed(next), nil)
}

func TestADenialEndsTheAttempt(t *testing.T) {
	made := open(t)
	for _, step := range []declaration.Step{declaration.StepAccess, declaration.StepRules} {
		plan := wire.NewID()
		refused := denied(made.begin(made.wish(plan, "one "+string(step))), step)
		made.end(refused, nil)
		_, err := made.instances[0].Begin(t.Context(), made.wish(plan, "two "+string(step)))
		if !errors.Is(err, declaration.ErrStepUsed) {
			t.Errorf("another declaration after a denial at %s: %v", step, err)
		}
		second := made.wish(plan, "three "+string(step))
		second.Attempt.Number, second.RetryOf = 2, refused.Decision.StepEvidence
		if _, err := made.instances[0].Begin(t.Context(), second); !errors.Is(err, declaration.ErrStep) {
			t.Errorf("a second attempt after a denial at %s: %v", step, err)
		}
	}
	// Only what the rules say no to is a sign that somebody else steers the agent.
	if len(made.refused) != 1 || made.refused[0].Decision.Step != declaration.StepRules {
		t.Errorf("told of %+v", made.refused)
	}
}

func TestASecondAttemptCitesTheEndOfTheFirst(t *testing.T) {
	made, plan := open(t), wire.NewID()
	made.end(made.allowed(made.begin(made.wish(plan, "one"))), nil)
	second := made.wish(plan, "two")
	second.Attempt.Number, second.StepToken, second.RetryOf = 2, wire.NewID(), entry(7)
	refused := func(when string) {
		t.Helper()
		if _, err := made.instances[0].Begin(t.Context(), second); !errors.Is(err, declaration.ErrStep) {
			t.Errorf("%s: %v", when, err)
		}
	}
	refused("while the first attempt can be used")
	made.execute(`UPDATE attempt SET ending = $1`, map[string]any{
		"result": "failed", "reason": "target_error", "evidence": entry(8),
	})
	refused("with another entry")
	second.RetryOf = entry(8)
	made.begin(second)
}

func TestAKeyBelongsToOneRequest(t *testing.T) {
	made := open(t)
	for range 10 {
		key := string(wire.NewID())
		var begun atomic.Int32
		together(4, func(index int) {
			wish := made.wish(wire.NewID(), key)
			wish.Content = wire.SHA256([]byte(fmt.Sprint(index)))
			_, err := made.instances[index%2].Begin(t.Context(), wish)
			switch {
			case err == nil:
				begun.Add(1)
			case !errors.Is(err, declaration.ErrOtherRequest):
				t.Error(err)
			}
		})
		if begun.Load() != 1 {
			t.Errorf("%d requests have begun with one key", begun.Load())
		}
	}
}

func TestNothingChangesWithoutItsEvent(t *testing.T) {
	made, plan := open(t), wire.NewID()
	down := errors.New("no event")
	begun := made.begin(made.wish(plan, "one"))
	waiting, opened := made.referred(begun)
	made.breaks(down)
	if err := made.instances[0].End(t.Context(), waiting, opened); !errors.Is(err, down) {
		t.Errorf("a referral: %v", err)
	}
	refused := denied(begun, declaration.StepRules)
	if err := made.instances[0].End(t.Context(), refused, nil); !errors.Is(err, down) {
		t.Errorf("a denial: %v", err)
	}
	if count := made.count("SELECT count(*) FROM referral"); count != 0 {
		t.Errorf("%d referrals", count)
	}
	made.breaks(nil)
	made.end(refused, nil)
}
