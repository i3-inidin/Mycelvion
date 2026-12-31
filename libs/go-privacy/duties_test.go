// Tests of what the steps of a duty add up to, and of answers that K17 cannot use.

package privacy

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// proof returns a proof with one entry of the evidence chain.
func proof(sequence uint64) Proof {
	return Proof{Evidence: []wire.EvidenceRef{{Sequence: sequence, Hash: wire.SHA256([]byte("entry"))}}}
}

func TestTheProofsOfAllStepsAreConfirmed(t *testing.T) {
	request := row{Task: Task{Request: wire.NewID(), Kind: Erasure}, state: waiting}
	then := time.Now().Add(time.Hour)
	first, err := request.after(GoesOn(then, proof(1)), nil)
	if err != nil || first.state != waiting || !first.begun {
		t.Fatalf("after a step: %+v, %v", first, err)
	}
	second, err := first.after(GoesOn(then, proof(2)), nil)
	if err != nil {
		t.Fatal(err)
	}
	last, err := second.after(NothingHeld(), nil)
	if err != nil || last.state != answered || last.said.Result != resultDone || len(last.said.Evidence) != 2 {
		t.Errorf("after the last step: %+v, %v", last, err)
	}
	if len(first.said.Evidence) != 1 {
		t.Error("a later step changes an earlier one")
	}
}

// K17 learns of a repetition when a step has erased something, also when it leaves the rest open. Without a proof
// nothing says that something had come back.
func TestAStepWithAProofHasFoundSomething(t *testing.T) {
	const rest = "nobody has looked for the person in letters"
	for name, tried := range map[string]struct {
		answer Answer
		wanted state
	}{
		"erased, and a rest is open":     {LeavesOpen(rest, proof(1)), repeated},
		"nothing found, a rest is open":  {LeavesOpen(rest, Proof{}), confirmed},
		"nothing found":                  {NothingHeld(), confirmed},
		"destroyed keys, a rest is open": {LeavesOpen(rest, Proof{Certificates: []wire.ID{wire.NewID()}}), repeated},
	} {
		request := row{Task: Task{Request: wire.NewID(), Kind: Erasure}, state: repeating}
		if after, err := request.after(tried.answer, nil); err != nil || after.state != tried.wanted {
			t.Errorf("%s: the request is %q (%v) instead of %q", name, after.state, err, tried.wanted)
		}
	}
}

func TestAnswersThatK17CannotUseAreFaults(t *testing.T) {
	var many []wire.EvidenceRef
	for number := range uint64(maxProof + 1) {
		many = append(many, proof(number).Evidence...)
	}
	for name, tried := range map[string]struct {
		kind   Kind
		answer Answer
		fault  string
	}{
		"nothing":                       {Erasure, Answer{}, "no answer"},
		"access without the data":       {Access, Done(Proof{}), "handed over"},
		"access without an export":      {Access, HandsOver(), "names no export"},
		"data for an erasure":           {Erasure, HandsOver(), "names no export"},
		"a part that nobody can decide": {Objection, LeavesOpen("", Proof{}), "without a note"},
		"too many proofs":               {Erasure, Done(Proof{Evidence: many}), "at most"},
	} {
		request := row{Task: Task{Request: wire.NewID(), Kind: tried.kind}, state: waiting}
		after, err := request.after(tried.answer, nil)
		if err == nil || !strings.Contains(err.Error(), tried.fault) {
			t.Errorf("%s: %+v, %v", name, after, err)
		}
		if after.state != waiting || after.begun {
			t.Errorf("%s: a fault changes the request", name)
		}
	}
}

func TestNothingFoundForAccessIsNothingHeld(t *testing.T) {
	request := row{Task: Task{Request: wire.NewID(), Kind: Access}, state: waiting}
	searched, err := request.after(GoesOn(time.Time{}, Proof{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if last, err := searched.after(NothingHeld(), nil); err != nil || last.said.Result != resultNothingHeld {
		t.Errorf("after the search: %+v, %v", last, err)
	}
}

// A component that is asked again names the same proofs once more. They must not use up what a confirmation
// can hold.
func TestAProofThatIsNamedAgainCountsOnce(t *testing.T) {
	first, second := proof(1), proof(2)
	both := Proof{Evidence: slices.Concat(first.Evidence, second.Evidence)}
	said, err := confirmation{}.with(Erasure, false, LeavesOpen("a part is open", first))
	if err != nil {
		t.Fatal(err)
	}
	said, err = said.with(Erasure, true, LeavesOpen("a part is open", both))
	if err != nil || !slices.Equal(said.Evidence, both.Evidence) {
		t.Errorf("confirmed are %+v, %v", said.Evidence, err)
	}
}

func TestAnAnswerCanHaveANote(t *testing.T) {
	said, err := confirmation{}.with(Access, false, NothingHeld().Noting("not looked for in letters"))
	if err != nil || said.Result != resultNothingHeld || said.Note != "not looked for in letters" {
		t.Errorf("confirmed is %+v, %v", said, err)
	}
}
