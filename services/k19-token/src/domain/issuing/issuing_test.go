package issuing_test

import (
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/decisions"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/issuing"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
)

// order is who is asked for a token, one after the other.
var order = []string{
	"position", "keys of k11.decision", "halts", "rights", "reservation", "reserve", "proof", "signature",
	"halts", "leave",
}

func TestATokenIsProvenBeforeItGetsOut(t *testing.T) {
	made := newWorld(t)
	approval := wire.NewID()
	issued, err := made.issuer().Issue(t.Context(), made.call, made.request("a", map[string]any{"approval": approval}))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(made.steps, order) {
		t.Errorf("asked %q instead of %q", made.steps, order)
	}
	kept := made.tokens[issued.Claims.ID]
	if !kept.Left || kept.Key != signingKey || made.usable() != 1 {
		t.Errorf("the ledger has %+v", kept)
	}
	if kept.Seen != 5 || kept.Authorized.Unix() != noon.Unix()-20 || kept.SignedIn.Unix() != noon.Unix()-600 {
		t.Errorf("revocations are compared with %+v", kept.Basis)
	}
	if !strings.Contains(issued.Token, string(issued.Claims.ID)) || issued.Evidence.Sequence != 7 {
		t.Errorf("issued %+v", issued)
	}
	proof := made.proven[0]
	fields, err := json.Marshal(proof.Fields)
	if err != nil {
		t.Fatal(err)
	}
	kind, _ := evidence.Types.EvidenceType(proof.Type)
	if err := kind.CheckFields(fields); err != nil {
		t.Errorf("proof %s: %v", fields, err)
	}
	for _, each := range []wire.ID{issued.Claims.ID, kept.Claims.Decisions.Gateway, approval} {
		if !strings.Contains(string(fields), string(each)) {
			t.Errorf("proof %s does not name %s", fields, each)
		}
	}
}

// at returns a function that does something before the step at a place in the order.
func at(place int, do func() error) func(string) error {
	count := 0
	return func(string) error {
		count++
		if count == place+1 {
			return do()
		}
		return nil
	}
}

func TestAStepThatFailsLeavesNothingToUse(t *testing.T) {
	for place, name := range order {
		made, broken := newWorld(t), errors.New("broken")
		request := made.request("a", nil)
		made.before = at(place, func() error { return broken })
		issued, err := made.issuer().Issue(t.Context(), made.call, request)
		if !errors.Is(err, broken) || issued.Token != "" {
			t.Errorf("%s at place %d fails: %+v, %v", name, place, issued, err)
		}
		if len(made.steps) != place+1 || made.usable() != 0 {
			t.Errorf("%s at place %d fails: %d tokens can be used, and then %q", name, place, made.usable(),
				made.steps[place:])
		}
		if place > slices.Index(order, "proof") && len(made.proven) != 1 {
			t.Errorf("%s at place %d was asked before the token was proven", name, place)
		}
		// Neither the same request nor a later decision has to suffer for it.
		made.before = func(string) error { return nil }
		if place%2 == 0 {
			request = made.request("b", nil)
		}
		if _, err := made.issuer().Issue(t.Context(), made.call, request); err != nil || made.usable() != 1 {
			t.Errorf("after %s at place %d has failed: %d tokens, %v", name, place, made.usable(), err)
		}
	}
}

func TestARevocationBetweenAnyTwoStepsCounts(t *testing.T) {
	for place := 1; place < len(order); place++ {
		made := newWorld(t)
		made.before = at(place, func() error {
			made.closePlan()
			return nil
		})
		issued, err := made.issuer().Issue(t.Context(), made.call, made.request("a", nil))
		if !errors.Is(err, ledger.ErrOver) || issued.Token != "" || made.usable() != 0 {
			t.Errorf("a plan closed before %s at place %d: %d tokens can be used, %v", order[place], place,
				made.usable(), err)
		}
	}
}

func TestTheSameRequestGetsTheSameToken(t *testing.T) {
	made := newWorld(t)
	request := made.request("a", nil)
	first, err := made.issuer().Issue(t.Context(), made.call, request)
	if err != nil {
		t.Fatal(err)
	}
	again := made.call
	again.Run = wire.NewID()
	second, err := made.issuer().Issue(t.Context(), again, request)
	if err != nil || first.Claims.ID != second.Claims.ID || made.proven[0].Key != made.proven[1].Key {
		t.Errorf("%s and then %s, %v", first.Claims.ID, second.Claims.ID, err)
	}
	// K13 finds the first entry only if everything about it is the same.
	if run := made.call.Run; !slices.Equal(made.runs, []wire.ID{run, run}) {
		t.Errorf("the entries belong to the runs %q instead of %s", made.runs, run)
	}
	_, err = made.issuer().Issue(t.Context(), made.call, made.request("b", nil))
	if !errors.Is(err, ledger.ErrStepTaken) {
		t.Errorf("another request for the attempt: %v", err)
	}
}

func TestWhatIsHaltedGetsNoToken(t *testing.T) {
	for _, each := range []halt.Use{
		{Scope: halt.ActionType, Target: "payment.create"}, {Scope: halt.Tool, Target: "erp-payments"},
		{Scope: halt.Tool, Target: "erp-payments@3.2.0"}, {Scope: halt.Key, Target: signingKey},
	} {
		made := newWorld(t)
		made.halted = []halt.Use{each}
		_, err := made.issuer().Issue(t.Context(), made.call, made.request("a", nil))
		if err == nil || made.usable() != 0 {
			t.Errorf("%s %s is halted: %v", each.Scope, each.Target, err)
		}
		if early := len(made.tokens) == 0; early == (each.Scope == halt.Key) {
			t.Errorf("%s %s is halted: %d tokens in the ledger", each.Scope, each.Target, len(made.tokens))
		}
	}
}

func TestOnlyTheSecondAttemptNamesTheFirst(t *testing.T) {
	first := &wire.EvidenceRef{Sequence: 3, Hash: wire.SHA256([]byte("first"))}
	for name, each := range map[string]struct {
		attempt int
		retry   *wire.EvidenceRef
		wanted  error
	}{
		"a first attempt that names one":   {1, first, issuing.ErrRetry},
		"a second attempt that names none": {2, nil, issuing.ErrRetry},
		"a second attempt":                 {2, first, nil},
	} {
		made := newWorld(t)
		made.call.Token.Step.Attempt = each.attempt
		request := made.request("a", nil)
		request.RetryOf = each.retry
		issued, err := made.issuer().Issue(t.Context(), made.call, request)
		if !errors.Is(err, each.wanted) || err == nil && issued.Claims.RetryOf != first {
			t.Errorf("%s: %+v, %v", name, issued.Claims.RetryOf, err)
		}
	}
}

func TestADecisionAboutSomethingElseCountsForNothing(t *testing.T) {
	changes := map[string]map[string]any{
		"another person": {"sub": "p-01h2xcejqtf2nbrexx3vqjhp49"},
		"another area":   {"area": "sales"},
		"another action": {"action": "payment.cancel"},
		"an old one":     {"iat": noon.Unix() - 70, "exp": noon.Unix() - 10},
	}
	for _, name := range slices.Sorted(maps.Keys(changes)) {
		made := newWorld(t)
		_, err := made.issuer().Issue(t.Context(), made.call, made.request("a", changes[name]))
		if !errors.Is(err, decisions.ErrRefused) || len(made.steps) != 2 {
			t.Errorf("%s: %v after %q", name, err, made.steps)
		}
	}
}
