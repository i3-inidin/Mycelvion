// Tests of the end of a request.

package requests

import (
	"testing"
	"time"
)

// Only the proof package is missing when every holder has confirmed. For an erasure the evidence chain also
// says that the keys are gone.
func TestWhenARequestIsFinished(t *testing.T) {
	asked := opened(Objection)
	asked.asks(noon)
	if asked.Finished() {
		t.Error("finished before anybody has confirmed")
	}
	for _, each := range []string{"k02", "k12", "k16"} {
		asked.says(t, each, NothingHeld, noon)
	}
	if !asked.Finished() {
		t.Errorf("not finished when everybody has confirmed: %s", asked.State())
	}
	erasure := withKeys(t, Erasure, Done)
	erasure.says(t, "k12", Done, noon)
	erasure.says(t, "k13", Done, noon)
	erasure.orders(noon, KeyExecuted)
	if erasure.State() != Closing || erasure.Finished() {
		t.Errorf("finished before the evidence chain has the certificates: %s", erasure.State())
	}
	erasure.Erased.Sequence = 7
	if !erasure.Finished() {
		t.Error("not finished with the certificates")
	}
	erasure.Note = "words"
	erasure.Complete(noon.Add(day))
	if erasure.State() != Complete || erasure.Finished() || erasure.Note != "" {
		t.Errorf("in the end: %+v", erasure)
	}
}

// The evidence chain gets a checkpoint every minute. When a request has waited for an hour since its last
// step, something is wrong.
func TestARequestThatNobodyProves(t *testing.T) {
	request := opened(Objection)
	request.asks(noon)
	request.says(t, "k02", NothingHeld, noon)
	request.says(t, "k12", NothingHeld, noon.Add(day))
	if request.Unproven(noon.Add(2 * day)) {
		t.Error("a request that waits for a holder")
	}
	last := noon.Add(3 * day)
	request.says(t, "k16", NothingHeld, last)
	if request.Unproven(last.Add(time.Hour-time.Second)) || !request.Unproven(last.Add(time.Hour)) {
		t.Error("not told after an hour")
	}
}

// The deadline goes on as long as anybody but a legal hold keeps the person waiting, also the controller.
func TestWhatThePersonIsStillOwed(t *testing.T) {
	request := opened(Erasure)
	request.asks(noon)
	if !request.Owed() {
		t.Error("nothing is owed while a holder is missing")
	}
	request.says(t, "k02", Done, noon)
	request.asks(noon.Add(time.Hour))
	request.says(t, "k12", Partial, noon.Add(time.Hour))
	request.says(t, "k16", RefusedHold, noon.Add(time.Hour))
	if request.State() != WaitingForDecision || !request.Owed() {
		t.Errorf("nothing is owed while the controller has to decide: %s", request.State())
	}
	request.Part("k12").State = PartDone
	if request.State() != KeptByLegalHold || request.Owed() {
		t.Errorf("something is owed although only a legal hold keeps the rest: %s", request.State())
	}
	request.Refused = true
	if request.Owed() {
		t.Error("something is owed after a refusal")
	}
}
