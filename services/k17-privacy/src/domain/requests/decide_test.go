// Tests of the decisions of the controller.

package requests

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// leftOpen returns an erasure in which K09 has left two objects open and all others are done. The real K09 lists
// none so far, because it cannot look for a person in objects of others (K09 LLD 3.7).
func leftOpen(t *testing.T) (request *Request, first, second wire.ID) {
	t.Helper()
	made := Request{ID: wire.NewID(), Kind: Erasure, Note: "please"}.Open([]Holder{
		{Component: "k02", First: true}, {Component: "k09"}, {Component: "k16"},
	}, noon)
	made.Told = true
	made.asks(noon)
	made.says(t, "k02", NothingHeld, noon)
	made.asks(noon.Add(quiet))
	made.says(t, "k16", Done, noon)
	first, second = wire.NewID(), wire.NewID()
	said := Confirmation{Result: Partial, Round: 1, Objects: []wire.ID{first, second}}
	if _, err := made.Confirm("k09", said, noon); err != nil {
		t.Fatal(err)
	}
	return &made, first, second
}

func TestASettlementClosesWhatAHolderHasLeftOpen(t *testing.T) {
	for name, each := range map[string]struct {
		decision Decision
		err      error
	}{
		"without a holder":         {Decision{}, ErrUnfit},
		"of no holder":             {Decision{Holder: "k07"}, ErrPart},
		"of a holder that is done": {Decision{Holder: "k16"}, ErrState},
		"without an object":        {Decision{Holder: "k09"}, nil},
		"with an object of nobody": {Decision{Holder: "k09", Erase: []wire.ID{wire.NewID()}}, ErrUnfit},
	} {
		request, _, _ := leftOpen(t)
		each.decision.Verdict = Settle
		if err := request.Decide(each.decision, noon); !errors.Is(err, each.err) {
			t.Errorf("%s: %v instead of %v", name, err, each.err)
		}
		wanted := WaitingForDecision
		if each.err == nil {
			wanted = Closing
		}
		if state := request.State(); state != wanted || (len(request.Decisions) == 1) != (each.err == nil) {
			t.Errorf("%s: the request is %s with %d decisions", name, state, len(request.Decisions))
		}
	}
}

func TestOnlyWhatIsNamedIsErased(t *testing.T) {
	request, first, _ := leftOpen(t)
	if err := request.Decide(Decision{Verdict: Settle, Holder: "k09", Erase: []wire.ID{first}}, noon); err != nil {
		t.Fatal(err)
	}
	if found := request.Decisions[0]; len(found.Erase) != 1 || !found.At.Equal(noon) {
		t.Errorf("decided: %+v", found)
	}
	objection := opened(Objection)
	objection.asks(noon)
	object := wire.NewID()
	said := Confirmation{Result: Partial, Round: 1, Objects: []wire.ID{object}}
	if _, err := objection.Confirm("k16", said, noon); err != nil {
		t.Fatal(err)
	}
	decision := Decision{Verdict: Settle, Holder: "k16", Erase: []wire.ID{object}}
	if err := objection.Decide(decision, noon); !errors.Is(err, ErrUnfit) {
		t.Errorf("an objection erases objects: %v", err)
	}
}

// A legal hold keeps an object for its owner as well as for the person of the request. What is gone already
// cannot be kept.
func TestALegalHoldKeepsAnObject(t *testing.T) {
	const lena, mats = wire.Pseudonym("p-lena"), wire.Pseudonym("p-mats")
	request, first, second := leftOpen(t)
	request.Subject = "p-mia"
	order := Decision{Verdict: Settle, Holder: "k09", Erase: []wire.ID{second, first, second}}
	if err := request.Decide(order, noon); err != nil {
		t.Fatal(err)
	}
	wanted := []wire.ID{first, second}
	slices.Sort(wanted)
	if found := request.Decisions[0].Erase; !slices.Equal(found, wanted) {
		t.Errorf("erased are %v", found)
	}
	belongings := map[wire.ID][]wire.Pseudonym{first: {mats, lena}, second: {}}
	if found := request.Concerned(belongings); !slices.Equal(found, []wire.Pseudonym{lena, mats, "p-mia"}) {
		t.Errorf("concerned are %v", found)
	}
	for held, kept := range map[wire.Pseudonym][]wire.ID{"p-nobody": nil, mats: {first}, "p-mia": wanted} {
		err := request.Free(belongings, []wire.Pseudonym{held})
		if errors.Is(err, ErrHeld) != (kept != nil) {
			t.Errorf("a hold on %s: %v", held, err)
		}
		for _, each := range kept {
			if !strings.Contains(err.Error(), string(each)) || strings.Contains(err.Error(), "p-") {
				t.Errorf("a hold on %s says %q", held, err)
			}
		}
	}
	if err := request.Free(nil, []wire.Pseudonym{"p-mia"}); err != nil {
		t.Errorf("without the objects: %v", err)
	}
}

// A request can be refused as long as it waits for somebody. Afterwards nothing can happen to it.
func TestARefusalEndsARequest(t *testing.T) {
	request, first, _ := leftOpen(t)
	for _, each := range []Decision{{Holder: "k09"}, {Erase: []wire.ID{first}}} {
		each.Verdict = Reject
		if err := request.Decide(each, noon); !errors.Is(err, ErrUnfit) {
			t.Errorf("a refusal of %+v: %v", each, err)
		}
	}
	if err := request.Decide(Decision{Verdict: Reject}, noon); err != nil {
		t.Fatal(err)
	}
	if state := request.State(); state != Rejected || request.Note != "" {
		t.Errorf("the request is %s, the note %q", state, request.Note)
	}
	for _, verdict := range []Verdict{Settle, Reject} {
		if err := request.Decide(Decision{Verdict: verdict, Holder: "k09"}, noon); err == nil {
			t.Errorf("%s after the end", verdict)
		}
	}
	closing, _, _ := leftOpen(t)
	if err := closing.Decide(Decision{Verdict: Settle, Holder: "k09"}, noon); err != nil {
		t.Fatal(err)
	}
	if err := closing.Decide(Decision{Verdict: Reject}, noon); !errors.Is(err, ErrState) {
		t.Errorf("a refusal after everything is done: %v", err)
	}
}
