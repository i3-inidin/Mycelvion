// Tests of an activation through K01 with a real database (K18 LLD part 2, 4.3).

package main

import (
	"encoding/json/v2"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

// wish is why the administrator wants the feature.
const wish = "customers ask for bookings at night"

// nowOn is what a component reads after an activation.
var nowOn = switches.Switch{Feature: booking, Area: "works", State: switches.On}

// prepare lets the administrator prepare the bookings in the area works.
func (s *stage) prepare() switches.Challenge {
	s.t.Helper()
	var prepared switches.Challenge
	code := s.call(in(administrator), "prepareActivation", client.Input{
		Path: map[string]string{"feature": booking}, Body: map[string]any{"areas": []string{"works"}},
	}, &prepared)
	if code != "" {
		s.t.Fatal(code)
	}
	return prepared
}

// confirm lets a person confirm an activation, with a change of what they send, and returns what they
// get or the code of the refusal.
func (s *stage) confirm(
	by callctx.Token, operation string, prepared switches.Challenge, change map[string]any,
) (switches.Result, string) {
	s.t.Helper()
	body := map[string]any{"warning_hash": prepared.WarningHash, "operator_responsibility": true}
	if operation == "confirmActivation" {
		body["phrase"], body["reason"], body["jurisdictions"] = prepared.Phrase, wish, []string{"DE", "EE"}
	}
	maps.Copy(body, change)
	path := map[string]string{"feature": booking, "challenge": string(prepared.ID)}
	var result switches.Result
	code := s.call(by, operation, client.Input{Path: path, Body: body}, &result)
	return result, code
}

// last returns the newest entry about a switch with who is behind it.
func (s *stage) last() (switches.Entry, trusttest.Entry) {
	s.t.Helper()
	entries := s.Chain.Entries("k18.feature")
	stored := entries[len(entries)-1]
	var fields switches.Entry
	if err := json.Unmarshal(stored.Fields, &fields); err != nil {
		s.t.Fatal(err)
	}
	return fields, stored
}

func TestAnAdministratorSwitchesAFeatureOn(t *testing.T) {
	stage := start(t, shipped(t))
	stage.allow()
	added := int64(len(shipped(t).Features))
	prepared := stage.prepare()
	feature, _ := shipped(t).Feature(booking)
	if !strings.Contains(prepared.Warning, feature.Title) || time.Until(prepared.Expires.Time) > 10*time.Minute {
		t.Errorf("prepared %+v", prepared)
	}
	result, code := stage.confirm(in(administrator), "confirmActivation", prepared, nil)
	if code != "" || result.Progress != switches.Confirmed || len(result.State) != 1 {
		t.Fatalf("result %+v, %s", result, code)
	}
	expect(t, result.State[0], switches.Record{
		Switch: nowOn, Version: added + 1, ChangedBy: administrator, Reason: wish,
		Jurisdictions: []string{"DE", "EE"}, WarningHash: prepared.WarningHash,
	})
	if event := stage.hear(added + 1); event.Kind != switches.Activated || len(event.Areas) != 1 {
		t.Errorf("event %+v", event)
	}
	if got, _ := stage.read("k11", "k11"); !slices.Equal(got.States, []switches.Switch{nowOn}) {
		t.Errorf("K11 gets %+v", got)
	}
	fields, entry := stage.last()
	if fields.Kind != switches.Activated || entry.Principal != administrator ||
		strings.Contains(string(entry.Fields), wish) {
		t.Errorf("entry %s of %s", entry.Fields, entry.Principal)
	}
	_, code = stage.confirm(in(administrator), "confirmActivation", prepared, nil)
	if code != "k18.conflict.challenge_ended" {
		t.Errorf("a second time: %q", code)
	}
}

func TestRefusalsAreCountedAndProven(t *testing.T) {
	stage := start(t, shipped(t))
	stage.allow()
	prepared, before := stage.prepare(), len(stage.proven())
	long := in(administrator)
	long.AuthTime = time.Now().Add(-6 * time.Minute).Unix()
	for number, step := range []struct {
		by      callctx.Token
		change  map[string]any
		code    string
		refusal switches.Refusal
	}{
		{long, nil, "k18.forbidden.sign_in_age", "sign_in_age"},
		{in(colleague), nil, "k18.invalid.confirmation", "person"},
		{in(administrator), map[string]any{"warning_hash": "sha256:0"}, "k18.invalid.confirmation", "warning_hash"},
		{in(administrator), nil, "k18.conflict.challenge_ended", "expired"},
	} {
		if _, code := stage.confirm(step.by, "confirmActivation", prepared, step.change); code != step.code {
			t.Errorf("step %d: %q", number, code)
		}
		if fields, entry := stage.last(); fields.Kind != switches.Refused || fields.Refusal != step.refusal ||
			entry.Principal != step.by.Subject || len(stage.proven()) != before+number+1 {
			t.Errorf("entry of step %d: %s of %s", number, entry.Fields, entry.Principal)
		}
	}
	for name, change := range map[string]map[string]any{
		"without the responsibility": {"operator_responsibility": false},
		"without a proper reason":    {"reason": "no"},
	} {
		_, code := stage.confirm(in(administrator), "confirmActivation", prepared, change)
		if code != "k18.invalid.request" {
			t.Errorf("%s: %q", name, code)
		}
	}
	if _, code := stage.confirm(in(employee), "confirmActivation", prepared, nil); code != "k18.forbidden.denied" {
		t.Errorf("without the right: %q", code)
	}
}

func TestTwoPeopleSwitchAFeatureOn(t *testing.T) {
	stage := start(t, shipped(t))
	stage.settings["ACTIVATION_PEOPLE"] = "2"
	stage.run(shipped(t))
	stage.allow()
	prepared := stage.prepare()
	result, code := stage.confirm(in(administrator), "confirmActivation", prepared, nil)
	if code != "" || result.Progress != switches.Waiting || len(result.State) != 0 {
		t.Fatalf("after the first person %+v, %s", result, code)
	}
	var got detail
	path := map[string]string{"feature": booking}
	if code := stage.call(in(colleague), "getFeature", client.Input{Path: path}, &got); code != "" {
		t.Fatal(code)
	}
	prepared.Reason, prepared.Jurisdictions, prepared.Expires = wish, []string{"DE", "EE"}, result.Expires
	if len(got.States) != 0 || !reflect.DeepEqual(got.Waiting, []switches.Challenge{prepared}) {
		t.Fatalf("the second person sees %+v", got)
	}
	result, code = stage.confirm(in(colleague), "confirmActivationSecondPerson", prepared, nil)
	if code != "" || len(result.State) != 1 {
		t.Fatalf("after the second person %+v, %s", result, code)
	}
	expect(t, result.State[0], switches.Record{
		Switch: nowOn, Version: result.State[0].Version, ChangedBy: administrator, ConfirmedBy: colleague,
		Reason: wish, Jurisdictions: prepared.Jurisdictions, WarningHash: prepared.WarningHash,
	})
	if fields, entry := stage.last(); !fields.SecondPerson || entry.Principal != colleague {
		t.Errorf("entry %s of %s", entry.Fields, entry.Principal)
	}
	asked := stage.Rules.Asked()
	if last := asked[len(asked)-1]; !last.SecondPerson || last.Subject != colleague {
		t.Errorf("K03 was asked %+v", last)
	}
}
