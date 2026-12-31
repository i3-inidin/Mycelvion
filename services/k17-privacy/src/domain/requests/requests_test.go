// Tests of how a request goes on: whom K17 asks when, and what counts as an answer.

package requests

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

// opened returns a request that asks K02, K12 and K16.
func opened(kind Kind) *Request {
	made := Request{ID: wire.NewID(), Kind: kind}.Open([]Holder{
		{Component: "k02", First: true}, {Component: "k12"}, {Component: "k16", Exports: true},
	}, noon)
	made.Told = true
	return &made
}

// asks says whom K17 asks at a time, e.g. "new 1: k02, k12".
func (r *Request) asks(at time.Time) string {
	var lines []string
	for _, each := range r.Ask(at) {
		word := "again"
		if each.New {
			word = "new"
		}
		lines = append(lines, fmt.Sprintf("%s %d: %s", word, each.Round, strings.Join(each.Holders, ", ")))
	}
	return strings.Join(lines, "; ")
}

// says confirms a result in the round of the holder and expects that it counts.
func (r *Request) says(t *testing.T, component string, result Result, at time.Time) {
	t.Helper()
	said := Confirmation{Result: result, Round: r.Part(component).Round}
	if changed, err := r.Confirm(component, said, at); err != nil || !changed {
		t.Fatalf("%s confirms %s: %t, %v", component, result, changed, err)
	}
}

// expect compares what K17 asks at a time.
func (r *Request) expect(t *testing.T, at time.Time, wanted string) {
	t.Helper()
	if found := r.asks(at); found != wanted {
		t.Errorf("at %s K17 asks %q instead of %q", at.Sub(noon), found, wanted)
	}
}

func TestEverybodyIsAskedAtOnceUnlessItIsAnErasure(t *testing.T) {
	for _, kind := range Kinds {
		if kind == Erasure {
			continue
		}
		opened(kind).expect(t, noon, "new 1: k02, k12, k16")
	}
	opened(Erasure).expect(t, noon, "new 1: k02")
}

// As long as the person can sign in, something new can come. So the others wait until K02 has erased the
// person and an hour is over.
func TestAnErasureBeginsInK02(t *testing.T) {
	request := opened(Erasure)
	request.expect(t, noon, "new 1: k02")
	request.expect(t, noon.Add(5*time.Hour), "")
	erased := noon.Add(6 * time.Hour)
	if _, err := request.Confirm("k12", Confirmation{Result: Done, Round: 1}, erased); !errors.Is(err, ErrHolder) {
		t.Errorf("K12 confirms before it was asked: %v", err)
	}
	request.says(t, "k02", Done, erased)
	request.expect(t, erased.Add(59*time.Minute), "")
	request.expect(t, erased.Add(time.Hour), "new 1: k12, k16")
	request.says(t, "k12", Done, erased.Add(2*time.Hour))
	request.says(t, "k16", NothingHeld, erased.Add(2*time.Hour))
	if state := request.State(); state != Closing {
		t.Errorf("the request is %s", state)
	}
}

// If a legal hold keeps the directory entry, the others erase in time and once more when K02 has erased the
// person at last. What they have confirmed before, or confirm late, does not count.
func TestAnErasureInK02ThatComesLater(t *testing.T) {
	request := opened(Erasure)
	request.asks(noon)
	request.says(t, "k02", RefusedHold, noon)
	request.expect(t, noon, "new 1: k12, k16")
	request.says(t, "k12", Done, noon)
	request.says(t, "k16", Done, noon)
	if state := request.State(); state != KeptByLegalHold {
		t.Errorf("the request is %s", state)
	}
	free := noon.Add(100 * day)
	if request.Release([]string{"k02"}, free) || !request.Release([]string{"k12"}, free) {
		t.Error("K02 goes on exactly when no hold keeps its data")
	}
	request.expect(t, free, "new 2: k02")
	if request.Part("k12").State != PartState(Done) {
		t.Error("K12 is asked before K02 has erased the person")
	}
	request.says(t, "k02", Done, free)
	first := Confirmation{Result: Done, Round: 1}
	if changed, err := request.Confirm("k12", first, free); err != nil || changed {
		t.Errorf("the old confirmation again: %t, %v", changed, err)
	}
	if state := request.State(); state != WaitingForHolders || len(request.Missing()) != 0 {
		t.Errorf("the request is %s, missing %q", state, request.Missing())
	}
	request.expect(t, free.Add(time.Hour), "new 2: k12, k16")
	if changed, err := request.Confirm("k12", first, free.Add(time.Hour)); err != nil || changed {
		t.Errorf("the old confirmation in the new round: %t, %v", changed, err)
	}
	late := Confirmation{Result: Partial, Round: 1}
	if _, err := request.Confirm("k16", late, free.Add(time.Hour)); !errors.Is(err, ErrConfirmed) {
		t.Errorf("another result of the old round: %v", err)
	}
	request.says(t, "k12", Done, free.Add(2*time.Hour))
	request.says(t, "k16", Done, free.Add(2*time.Hour))
	if state := request.State(); state != Closing {
		t.Errorf("the request is %s", state)
	}
}

func TestAHolderThatSeesAnotherHoldIsAskedOnceAnHour(t *testing.T) {
	request := opened(Erasure)
	request.asks(noon)
	request.says(t, "k02", RefusedHold, noon.Add(time.Minute))
	if request.Release(nil, noon.Add(59*time.Minute)) || !request.Release(nil, noon.Add(time.Hour)) {
		t.Error("it is not asked again after an hour")
	}
}

// Whoever does not answer is asked again before the transport forgets the event, and after 14 days it is a
// matter for people, once.
func TestWhoDoesNotAnswer(t *testing.T) {
	request := opened(Access)
	request.asks(noon)
	request.says(t, "k02", NothingHeld, noon)
	request.expect(t, noon.Add(6*day-time.Second), "")
	request.expect(t, noon.Add(6*day), "again 1: k12, k16")
	request.says(t, "k12", Partial, noon.Add(6*day))
	request.expect(t, noon.Add(12*day), "again 1: k16")
	if missing := request.Delay(noon.Add(14*day - time.Second)); missing != nil {
		t.Errorf("too early %q are missing", missing)
	}
	for _, wanted := range [][]string{{"k16"}, nil} {
		if missing := request.Delay(noon.Add(14 * day)); !slices.Equal(missing, wanted) {
			t.Errorf("%q are missing instead of %q", missing, wanted)
		}
	}
	request.says(t, "k16", Partial, noon.Add(15*day))
	if state := request.State(); state != WaitingForDecision {
		t.Errorf("the request is %s", state)
	}
}

func TestWhichConfirmationCounts(t *testing.T) {
	export := Confirmation{Result: Done, Round: 1, Export: "/v1/data-requests/1/usage"}
	objects := Confirmation{Result: Partial, Round: 1, Objects: []wire.ID{wire.NewID()}}
	for name, each := range map[string]struct {
		kind Kind
		said Confirmation
		err  error
	}{
		"data that can be fetched":     {Access, export, nil},
		"data that nobody can fetch":   {Access, Confirmation{Result: Done, Round: 1}, ErrUnfit},
		"a hold against an access":     {Access, Confirmation{Result: RefusedHold, Round: 1}, ErrUnfit},
		"an export in another request": {Objection, export, ErrUnfit},
		"objects that are open":        {Rectification, objects, nil},
		"objects that are open and done": {
			Objection, Confirmation{Result: Done, Round: 1, Objects: objects.Objects}, ErrUnfit,
		},
		"a round that has not begun": {Objection, Confirmation{Result: Done, Round: 2}, ErrConfirmed},
	} {
		request := opened(each.kind)
		request.asks(noon)
		if _, err := request.Confirm("k16", each.said, noon); !errors.Is(err, each.err) {
			t.Errorf("%s: %v instead of %v", name, err, each.err)
		}
	}
	request := opened(Access)
	request.asks(noon)
	if _, err := request.Confirm("k07", export, noon); !errors.Is(err, ErrHolder) {
		t.Errorf("a component that is no holder: %v", err)
	}
	// K12 names no export in the registry, so it cannot say that it has data.
	for _, each := range []Result{Done, Partial} {
		export.Result = each
		if _, err := request.Confirm("k12", export, noon); !errors.Is(err, ErrUnfit) {
			t.Errorf("a holder without an export says %s: %v", each, err)
		}
	}
}

// Partial and refused results can be followed by another one. After a final one, or after the end, only the
// same confirmation is no error.
func TestAConfirmationIsFinal(t *testing.T) {
	request := opened(Objection)
	request.asks(noon)
	request.says(t, "k16", Partial, noon)
	request.says(t, "k16", Done, noon)
	done := Confirmation{Result: Done, Round: 1}
	if changed, err := request.Confirm("k16", done, noon); err != nil || changed {
		t.Errorf("the same confirmation: %t, %v", changed, err)
	}
	if _, err := request.Confirm("k16", Confirmation{Result: Partial, Round: 1}, noon); !errors.Is(err, ErrConfirmed) {
		t.Errorf("another one after a final one: %v", err)
	}
	request.Ended, request.Refused = noon, true
	if _, err := request.Confirm("k12", done, noon); !errors.Is(err, ErrConfirmed) {
		t.Errorf("one after the end: %v", err)
	}
	if state := request.State(); state != Rejected {
		t.Errorf("the request is %s", state)
	}
}

func TestDueInAMonth(t *testing.T) {
	for from, wanted := range map[string]string{
		"2026-01-14": "2026-02-14", "2026-01-31": "2026-02-28", "2028-01-30": "2028-02-29",
		"2026-12-31": "2027-01-31", "2026-08-31": "2026-09-30",
	} {
		at, err := time.Parse(time.DateOnly, from)
		if err != nil {
			t.Fatal(err)
		}
		if found := month(at).Format(time.DateOnly); found != wanted {
			t.Errorf("a request of %s is due on %s instead of %s", from, found, wanted)
		}
	}
}
