// Tests of what a component does when its database comes back from a backup.

package privacy_test

import (
	"fmt"
	"slices"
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

// restored puts the database back to a time before every request, when it had something about people, and starts
// the component again. What it does before is not the subject; it returns as soon as the component can be called.
func (s *stage) restored(t *testing.T, people ...wire.Pseudonym) *stage {
	t.Helper()
	for _, person := range people {
		s.Give(t, person)
	}
	s.Restore(t)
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
				made.Give(t, person)
				requests = append(requests, made.k17.Open(t, privacy.Erasure, person))
				made.k17.Confirmed(t, requests[len(requests)-1], 1)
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

// A legal hold that is in force now keeps what came back. The component says so and works.
func TestALegalHoldKeepsWhatCameBack(t *testing.T) {
	made, person := start(t), privacytest.Somebody()
	made.Give(t, person)
	made.k17.Confirmed(t, made.k17.Open(t, privacy.Erasure, person), 1)
	made.k17.Hold(person)
	again := made.restored(t, person)
	again.unit.Address()
	if !again.Has(t, person) {
		t.Error("the component erases what a legal hold keeps")
	}
	if !slices.ContainsFunc(again.unit.Log.Messages(), func(message string) bool {
		return strings.Contains(message, "a legal hold keeps what came back")
	}) {
		t.Error("nobody learns that a legal hold keeps what was erased")
	}
}

// A database that is put back while the component runs is noticed without a start.
func TestARunningComponentNoticesARestore(t *testing.T) {
	made, person := start(t), privacytest.Somebody()
	made.Give(t, person)
	made.k17.Confirmed(t, made.k17.Open(t, privacy.Erasure, person), 1)
	made.Give(t, person)
	made.Restore(t)
	for end := time.Now().Add(90 * time.Second); made.Has(t, person); time.Sleep(time.Second) {
		if time.Now().After(end) {
			t.Fatal("nobody notices that the database is older than before")
		}
	}
}
