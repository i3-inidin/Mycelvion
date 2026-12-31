// Tests of what people see and do through K01 (K18 LLD part 2, 4.1, 4.2 and 4.4).

package main

import (
	"bytes"
	"encoding/json/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

const (
	administrator = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	employee      = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp42")
	colleague     = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp43")

	reason = "customers in Põhja-Tallinn did not want it"
)

// administrators are the people who may switch features.
var administrators = []wire.Pseudonym{administrator, colleague}

// listed is what the operation listFeatures answers.
type listed struct {
	Features   []api.Feature        `json:"features"`
	HardLimits []switches.HardLimit `json:"hard_limits"`
}

// detail is what the operation getFeature answers.
type detail struct {
	api.Feature

	History []switches.Record    `json:"history"`
	Waiting []switches.Challenge `json:"waiting"`
}

// allow lets the administrators switch some features in the area works, or all of them.
func (s *stage) allow(features ...string) {
	s.Rules.Allow(func(asked trusttest.Asked) bool {
		return slices.Contains(administrators, asked.Subject) && asked.Action == "feature.manage" &&
			asked.Resource.Attributes["area"] == "works" && (len(features) == 0 ||
			slices.ContainsFunc(features, func(name string) bool { return asked.Resource.ID == name+"@works" }))
	})
}

// call calls an operation through K01 and returns the code of a refusal.
func (s *stage) call(token callctx.Token, operation string, input client.Input, answer any) string {
	s.t.Helper()
	calls := s.Client("k01", client.Provider{
		Workload: "k18-features", Address: s.unit.Address(), Contract: api.Features,
	}, s.Issuer.Session(token))
	call := callctx.NewCall("operations")
	call.Token = &token
	ctx, end := callctx.With(s.t.Context(), call)
	defer end()
	_, err := calls.Call(ctx, operation, input, answer)
	if err == nil {
		return ""
	}
	received, answered := client.Received(err)
	if !answered {
		s.t.Fatalf("%s: %v", operation, err)
	}
	return received.Code
}

// in returns the token of a person who works in the area works.
func in(person wire.Pseudonym) callctx.Token {
	return callctx.Token{Subject: person, Area: "works"}
}

// off returns the request that switches a feature off.
func off(feature, reason string, areas ...wire.Area) client.Input {
	return client.Input{
		Path: map[string]string{"feature": feature}, Body: map[string]any{"areas": areas, "reason": reason},
	}
}

// expect fails the test unless a record is as expected, whatever its time and its place in the chain.
func expect(t *testing.T, got, expected switches.Record) {
	t.Helper()
	got.Changed, got.Evidence = wire.Timestamp{}, wire.EvidenceRef{}
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("record   %+v\nexpected %+v", got, expected)
	}
}

// expectOff fails the test unless the newest of some records says that the administrator has switched
// off the bookings in the area works.
func expectOff(t *testing.T, records []switches.Record, number int64) {
	t.Helper()
	if len(records) == 0 {
		t.Fatal("nothing was switched off")
	}
	expect(t, records[0], switches.Record{
		Switch:  switches.Switch{Feature: booking, Area: "works", State: switches.Off},
		Version: number, ChangedBy: administrator, Reason: reason,
	})
}

// Numbers begin again in a new epoch of the evidence chain, so the entry has one that is taken.
func TestAfterALossOfTheChainAFeatureCanBeSwitchedOff(t *testing.T) {
	stage := start(t, shipped(t))
	stage.allow()
	added := int64(len(shipped(t).Features))
	stage.write(switches.Entry{
		Feature: booking, Areas: []wire.Area{"works"}, Kind: switches.Activated, StateVersion: added + 1,
	})
	stage.hear(added + 1)
	stage.Chain.Lose(len(stage.Chain.Entries("")))
	var made []switches.Record
	if code := stage.call(in(administrator), "deactivateFeature", off(booking, reason, "works"), &made); code != "" {
		t.Fatal(code)
	}
	expectOff(t, made, added+2)
	stage.hear(added + 2)
	expected := []switches.Switch{{Feature: booking, Area: "works", State: switches.Off}}
	if got, code := stage.read("k11", "k11"); code != "" || !slices.Equal(got.States, expected) {
		t.Errorf("K11 gets %+v, %s", got, code)
	}
}

// The chain has taken the entry, K18 has not stored the change, and then the chain has lost entries.
func TestAFeatureThatWasSwitchedOffBeforeALossIsOff(t *testing.T) {
	stage := start(t, shipped(t))
	added := int64(len(shipped(t).Features))
	change := switches.Entry{Feature: booking, Areas: []wire.Area{"works"}, Kind: switches.Activated}
	change.StateVersion = added + 1
	stage.write(change)
	stage.hear(added + 1)
	if err := stage.unit.Stop(); err != nil {
		t.Fatal(err)
	}
	stage.unit = nil
	change.Kind, change.StateVersion = switches.Deactivated, added+2
	stage.write(change)
	stage.Chain.Lose(len(stage.Chain.Entries("")))
	stage.run(shipped(t))
	expected := []switches.Switch{{Feature: booking, Area: "works", State: switches.Off}}
	if got, code := stage.read("k11", "k11"); code != "" || !slices.Equal(got.States, expected) {
		t.Errorf("K11 gets %+v, %s", got, code)
	}
}

func TestAnAdministratorSwitchesAFeatureOff(t *testing.T) {
	stage := start(t, shipped(t))
	stage.allow()
	added := int64(len(shipped(t).Features))
	stage.write(switches.Entry{
		Feature: booking, Areas: []wire.Area{"trade", "works"}, Kind: switches.Activated, StateVersion: added + 1,
	})
	for _, text := range []string{reason, "somebody else has the same wish later"} {
		var made []switches.Record
		if code := stage.call(in(administrator), "deactivateFeature", off(booking, text, "works"), &made); code != "" {
			t.Fatal(code)
		}
		expectOff(t, made, added+2)
	}
	if event := stage.hear(added + 2); event.Kind != switches.Deactivated {
		t.Errorf("event %+v", event)
	}
	if got, _ := stage.read("k11", "k11"); !slices.Equal(got.States, []switches.Switch{
		{Feature: booking, Area: "trade", State: switches.On},
		{Feature: booking, Area: "works", State: switches.Off},
	}) {
		t.Errorf("K11 gets %+v", got)
	}
	var got detail
	path := map[string]string{"feature": booking}
	if code := stage.call(in(administrator), "getFeature", client.Input{Path: path}, &got); code != "" {
		t.Fatal(code)
	}
	expectOff(t, got.States, added+2)
	expectOff(t, got.History, added+2)
	if len(got.History) != 2 || got.History[1].State != switches.On || len(got.LegalPoints) == 0 {
		t.Errorf("history %+v", got)
	}
}

func TestTheChainKnowsWhoAndTheHashOfTheReason(t *testing.T) {
	stage := start(t, shipped(t))
	stage.allow()
	if code := stage.call(in(administrator), "deactivateFeature", off(booking, reason, "works"), nil); code != "" {
		t.Fatal(code)
	}
	entries := stage.Chain.Entries("k18.feature")
	last := entries[len(entries)-1]
	var fields switches.Entry
	if err := json.Unmarshal(last.Fields, &fields); err != nil {
		t.Fatal(err)
	}
	if last.Principal != administrator || fields.Kind != switches.Deactivated ||
		fields.ReasonHash != wire.SHA256([]byte(reason)) || bytes.Contains(last.Fields, []byte(reason)) {
		t.Errorf("entry %s of %s", last.Fields, last.Principal)
	}
	if stage.Vault.Used("wrap k18.data") == 0 {
		t.Error("the reason is not sealed")
	}
}

func TestPeopleSeeTheFeaturesTheyMaySwitch(t *testing.T) {
	stage := start(t, shipped(t))
	stage.allow(booking, "front.voice")
	if code := stage.call(in(administrator), "deactivateFeature", off(booking, reason, "works"), nil); code != "" {
		t.Fatal(code)
	}
	var got listed
	if code := stage.call(in(administrator), "listFeatures", client.Input{}, &got); code != "" {
		t.Fatal(code)
	}
	if len(got.Features) != 2 || got.Features[0].ID != booking || len(got.Features[0].States) != 1 ||
		len(got.Features[1].States) != 0 || len(got.HardLimits) != len(shipped(t).HardLimits) {
		t.Errorf("features %+v", got)
	}
}

func TestOnlyPeopleWithTheRightSwitchFeatures(t *testing.T) {
	stage := start(t, shipped(t))
	stage.allow()
	for name, step := range map[string]struct {
		token   callctx.Token
		request client.Input
		code    string
	}{
		"without the right":       {in(employee), off(booking, reason, "works"), "k18.forbidden.denied"},
		"in another area":         {in(administrator), off(booking, reason, "works", "trade"), "k18.forbidden.denied"},
		"that does not exist":     {in(administrator), off("front.nothing", reason, "works"), "k18.invalid.not_found"},
		"without a proper reason": {in(administrator), off(booking, "no", "works"), "k18.invalid.request"},
	} {
		if code := stage.call(step.token, "deactivateFeature", step.request, nil); code != step.code {
			t.Errorf("a feature %s: %q", name, code)
		}
	}
	if code := stage.call(in(employee), "listFeatures", client.Input{}, nil); code != "k18.forbidden.denied" {
		t.Errorf("the list without the right: %q", code)
	}
	if proven := stage.proven(); len(proven) != len(shipped(t).Features) {
		t.Errorf("%d entries, although nobody could switch anything", len(proven))
	}
}

func TestWithoutKeysOrProofEverythingStays(t *testing.T) {
	stage := start(t, shipped(t))
	stage.allow()
	attempt := func() string {
		return stage.call(in(administrator), "deactivateFeature", off(booking, reason, "works"), nil)
	}
	stage.Vault.Fail("halted.provider")
	if code := attempt(); code != "k18.halted.keys" {
		t.Errorf("without keys: %q", code)
	}
	stage.Vault.Fail("")
	stage.Chain.Fail("halted.provider")
	if code := attempt(); code != "k18.halted.evidence" {
		t.Errorf("without the evidence chain: %q", code)
	}
	stage.Chain.Fail("")
	if got, code := stage.read("k11", "k11"); code != "" || len(got.States) != 0 {
		t.Errorf("K11 gets %+v, %s", got, code)
	}
	if code := attempt(); code != "" {
		t.Errorf("afterwards: %q", code)
	}
}
