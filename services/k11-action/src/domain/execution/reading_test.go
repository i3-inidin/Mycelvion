package execution_test

import (
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

// stored lets the records have an execution of the mail to Ben in some state.
func (w *world) stored(state execution.State) execution.Execution {
	made := execution.Execution{
		ID: wire.NewID(), Declared: w.declared, State: state, Receipt: execution.Receipt{Hash: wire.SHA256(nil)},
	}
	w.known = &made
	return made
}

// person returns the token of somebody who acts without an agent.
func person(who wire.Pseudonym) *callctx.Token { return &callctx.Token{Subject: who, Area: "finance"} }

func TestOnlyWhoItIsAboutFindsAnExecution(t *testing.T) {
	elsewhere, other, throughK05 := person(anna), token(), person(anna)
	elsewhere.Area = "sales"
	other.Actor = &callctx.Actor{Subject: "a-2"}
	throughK05.Actor = &callctx.Actor{Subject: "k05"}
	for name, each := range map[string]struct {
		token *callctx.Token
		found bool
	}{
		"the agent":                       {token(), true},
		"the principal":                   {person(anna), true},
		"the principal through a unit":    {throughK05, true},
		"another agent of the principal":  {other, false},
		"another person":                  {person("p-2"), false},
		"the principal from another area": {elsewhere, false},
		"nobody":                          {nil, false},
	} {
		w := newWorld(t)
		stored := w.stored(execution.Done)
		found, err := w.executor.Find(t.Context(), stored.ID, each.token)
		switch {
		case each.found && (err != nil || found.ID != stored.ID || found.Evidence.Sequence != 3):
			t.Errorf("%s gets %+v, %v", name, found, err)
		case !each.found && (!errors.Is(err, declaration.ErrUnknown) || found.ID != ""):
			t.Errorf("%s gets %+v, %v", name, found, err)
		}
	}
}

// What is on its way may have been sent or not, and nobody may take it for an outcome.
func TestWhatIsOnItsWayHasNoOutcome(t *testing.T) {
	w := newWorld(t)
	found, err := w.executor.Find(t.Context(), w.stored(execution.Sending).ID, person(anna))
	if err != nil || found.State != execution.Unresolved || found.Receipt.Hash != "" ||
		found.Evidence != (wire.EvidenceRef{}) || found.Parameters != nil {
		t.Errorf("%+v, %v", found, err)
	}
	if w.wasAsked("proven") || w.wasAsked("parameters") {
		t.Errorf("asked %q", w.asked)
	}
}

func TestAnOutcomeWithoutItsProofIsNotShown(t *testing.T) {
	w := newWorld(t)
	w.failures["proven"] = down
	if found, err := w.executor.Find(t.Context(), w.stored(execution.Done).ID, token()); !errors.Is(err, down) {
		t.Errorf("%+v, %v", found, err)
	}
}

// Only a person finds out an outcome, so only a person sees what the action was, and only until it is known.
func TestOnlyWhoFindsItOutSeesTheParameters(t *testing.T) {
	for name, each := range map[string]struct {
		state execution.State
		token *callctx.Token
		shown bool
	}{
		"a person who may have to":  {execution.Unresolved, person(anna), true},
		"an agent":                  {execution.Unresolved, token(), false},
		"a person, when it is done": {execution.Done, person(anna), false},
	} {
		w := newWorld(t)
		found, err := w.executor.Find(t.Context(), w.stored(each.state).ID, each.token)
		if err != nil || (found.Parameters != nil) != each.shown || w.wasAsked("parameters") != each.shown {
			t.Errorf("%s gets %s, %v", name, found.Parameters, err)
		}
	}
	w := newWorld(t)
	w.failures["parameters"] = down
	if _, err := w.executor.Find(t.Context(), w.stored(execution.Unresolved).ID, person(anna)); !errors.Is(err, down) {
		t.Errorf("without K18: %v", err)
	}
}
