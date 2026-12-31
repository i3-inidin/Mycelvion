// Tests of what a component does when its database comes back from a backup.

package privacy_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// erased lets the component have something about a person and erase it. It returns the request when the component
// knows that K17 has the confirmation.
func (s *stage) erased(t *testing.T, person wire.Pseudonym) wire.ID {
	t.Helper()
	s.Give(t, person)
	request := s.k17.Open(t, privacy.Erasure, person)
	s.k17.Confirmed(t, request, 1)
	for end := time.Now().Add(30 * time.Second); s.Knows(t, request); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the component does not note that K17 has the confirmation")
		}
	}
	return request
}

// restored puts the database back to a time before every request, when it had something about people, and starts
// the component again. What it does before is not the subject; it returns as soon as the component can be called.
func (s *stage) restored(t *testing.T, people ...wire.Pseudonym) *stage {
	t.Helper()
	for _, person := range people {
		s.Give(t, person)
	}
	s.Restore(t)
	return s.restarted(t)
}

// restarted ends the component and starts it again.
func (s *stage) restarted(t *testing.T) *stage {
	t.Helper()
	if err := s.unit.Stop(); err != nil {
		t.Fatal(err)
	}
	again := &stage{
		Simulation: &privacytest.Simulation{Open: s.Open}, kernel: s.kernel, k17: s.k17, settings: s.settings,
	}
	again.unit = again.kernel.Start(again.Component(), again.settings)
	again.unit.Log.Attribute(t, "ready", "address")
	return again
}

// forgets waits until the component has nothing to do any more for a request that was refused.
func (s *stage) forgets(t *testing.T, request wire.ID) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); s.Knows(t, request); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the component still has to erase for a request that was refused")
		}
	}
}

// refusal returns the code with which the component refuses K17, or an empty one.
func (s *stage) refusal(t *testing.T, operation *contract.Operation, request wire.ID) string {
	t.Helper()
	address := "https://" + s.unit.Log.Attribute(t, "ready", "address")
	calls := s.kernel.Client("k17", client.Provider{
		Workload: "k16", Address: address, Contract: privacytest.Budget,
	}, nil)
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall(privacy.Purpose))
	defer cancel()
	_, err := calls.Call(ctx, operation.ID, client.Input{Path: map[string]string{"request": string(request)}}, nil)
	received, refused := client.Received(err)
	if err != nil && !refused {
		t.Fatal(err)
	}
	return received.Code
}

// What the component has erased and what came back with a backup goes again before anybody gets an answer, and K17
// learns of it. Whoever has not asked for an erasure keeps their data.
func TestARestoredComponentErasesAgain(t *testing.T) {
	for name, open := range map[string]string{
		"which finds everything":       "",
		"which cannot look for a part": "nobody has looked for the person in letters",
	} {
		t.Run(name, func(t *testing.T) {
			made := play(t, &privacytest.Simulation{Open: open})
			first, second, other := privacytest.Somebody(), privacytest.Somebody(), privacytest.Somebody()
			var requests []wire.ID
			for _, person := range []wire.Pseudonym{first, second} {
				requests = append(requests, made.erased(t, person))
			}
			made.k17.Complete(t, requests[0])
			made.k17.Fail(true)
			again := made.restored(t, first, second, other)
			export, _ := privacytest.Budget.Operation("exportUsage")
			if code := again.refusal(t, export, wire.NewID()); code != "k16.halted.provider" {
				t.Errorf("before K17 has said what is missing, the component answers with %q", code)
			}
			if report := again.unit.Report(); report.Ready ||
				!strings.Contains(fmt.Sprint(report.Reasons), "erasures from before a restore") {
				t.Errorf("the health report: %+v", report)
			}
			made.k17.Fail(false)
			again.unit.Address()
			if again.Has(t, first) || again.Has(t, second) || !again.Has(t, other) {
				t.Error("the component is ready, but not everybody was erased again, or somebody who has not asked")
			}
			for _, each := range requests {
				if said := again.k17.Repeated(t, each); said.Repeated.IsZero() || open == "" && said.Result != "done" {
					t.Errorf("K17 learns %+v", said)
				}
			}
			if code := again.refusal(t, export, wire.NewID()); code != "k16.invalid.not_found" {
				t.Errorf("afterwards the component answers with %q", code)
			}
		})
	}
}

// When nothing came back, nothing was carried out again, and nobody says so: neither after a restore nor at the
// first start of a version that asks K17.
func TestNothingCameBack(t *testing.T) {
	for name, open := range map[string]string{
		"which finds everything":       "",
		"which cannot look for a part": "nobody has looked for the person in letters",
	} {
		t.Run(name, func(t *testing.T) {
			made, person := play(t, &privacytest.Simulation{Open: open}), privacytest.Somebody()
			request := made.erased(t, person)
			again := made.restored(t)
			again.unit.Address()
			if said := made.k17.Repetitions(t, request); len(said) != 0 || again.Knows(t, request) {
				t.Errorf("K17 learns of something that has not happened: %+v", said)
			}
		})
	}
}

// A legal hold that is in force now keeps what came back. The component says so, also to K17, and works. That is
// so as well if the backup has the request from before it was carried out.
func TestALegalHoldKeepsWhatCameBack(t *testing.T) {
	for name, back := range map[string]func(t *testing.T, made *stage, person wire.Pseudonym, request wire.ID) *stage{
		"without the request": func(t *testing.T, made *stage, person wire.Pseudonym, _ wire.ID) *stage {
			return made.restored(t, person)
		},
		"with the open request": func(t *testing.T, made *stage, person wire.Pseudonym, request wire.ID) *stage {
			made.Give(t, person)
			made.Reopen(t, request)
			return made.restarted(t)
		},
	} {
		t.Run(name, func(t *testing.T) {
			made, person := start(t), privacytest.Somebody()
			request := made.erased(t, person)
			made.k17.Complete(t, request)
			made.k17.Hold(person)
			again := back(t, made, person, request)
			again.unit.Address()
			if said := made.k17.Repeated(t, request); said.Result != "refused_legal_hold" || said.Note == "" {
				t.Errorf("K17 learns %+v", said)
			}
			if !again.Has(t, person) || !again.Knows(t, request) {
				t.Error("the component erases what a legal hold keeps, or forgets that it has to")
			}
		})
	}
}

// What the controller has refused is not erased, whatever the component had done before: the person goes on, and
// what they make is theirs.
func TestARefusedErasureIsNotRepeated(t *testing.T) {
	made, person := start(t), privacytest.Somebody()
	request := made.erased(t, person)
	made.k17.Reject(t, request)
	again := made.restored(t, person)
	again.unit.Address()
	if !again.Has(t, person) || again.Knows(t, request) {
		t.Error("the component erases for a request that was refused")
	}
}

// The controller can refuse a request while a legal hold still keeps what came back. Then it stays.
func TestARefusalEndsARepetition(t *testing.T) {
	made, person := start(t), privacytest.Somebody()
	request := made.erased(t, person)
	made.k17.Hold(person)
	again := made.restored(t, person)
	made.k17.Repeated(t, request)
	made.k17.Reject(t, request)
	again.forgets(t, request)
	if !again.Has(t, person) {
		t.Error("the component has erased for a request that was refused")
	}
}

// A request can be open in the backup and refused since. The event does not come again, so the component asks before
// it erases anything.
func TestAnOpenRequestOfABackupCanBeRefused(t *testing.T) {
	made, person := start(t), privacytest.Somebody()
	made.Give(t, person)
	made.k17.Hold(person)
	request := made.k17.Open(t, privacy.Erasure, person)
	made.k17.Confirmed(t, request, 1)
	made.k17.RejectUnheard(request)
	made.k17.Release(t, person)
	made.Reopen(t, request)
	made.forgets(t, request)
	if !made.Has(t, person) {
		t.Error("the component erases for a request that was refused")
	}
}

// When K17 asks for a new round before it has said what the database lacks, the new round erases what came back,
// and the component does not answer before.
func TestANewRoundBeforeTheComparison(t *testing.T) {
	made, person := start(t), privacytest.Somebody()
	request := made.erased(t, person)
	made.k17.Fail(true)
	made.Give(t, person)
	made.Restore(t)
	made.k17.Resume(t, request)
	for end := time.Now().Add(30 * time.Second); !made.Knows(t, request); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the component does not keep the new round")
		}
	}
	again := made.restarted(t)
	again.k17.Fail(false)
	again.unit.Address()
	if again.Has(t, person) {
		t.Error("the component is ready, but somebody was not erased again")
	}
	if said := again.k17.Confirmed(t, request, 2); said.Result != "done" || said.Round != 2 {
		t.Errorf("K17 learns %+v", said)
	}
}

// A database that is put back while the component runs is noticed without a start.
func TestARunningComponentNoticesARestore(t *testing.T) {
	made, person := start(t), privacytest.Somebody()
	made.erased(t, person)
	made.Give(t, person)
	made.Restore(t)
	for end := time.Now().Add(90 * time.Second); made.Has(t, person); time.Sleep(time.Second) {
		if time.Now().After(end) {
			t.Fatal("nobody notices that the database is older than before")
		}
	}
}
