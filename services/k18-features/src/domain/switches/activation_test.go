// Tests of how people switch a feature on (K18 LLD part 2, 4.3).

package switches_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

// calls is a feature with everything that belongs into a warning.
var calls = switches.Feature{
	ID: voice, Title: "Voice calls", EffectWhenOff: "Calls are refused.",
	LegalPoints: []string{"telephone law", "consent to a recording"},
}

// desk is where people switch features, with everything behind it in memory.
type desk struct {
	*switches.Administration

	t     *testing.T
	store *store
	chain *chain
}

// open returns a desk of an installation in which dora has switched the calls off in the area works.
func open(t *testing.T, secondPerson bool) *desk {
	t.Helper()
	proven, stored := &chain{}, &store{}
	board := switches.New(release("0.4.0", voice), stored, proven)
	people := switches.NewAdministration(board, stored, &seal{}, api.Catalogue, secondPerson)
	_, err := people.Deactivate(t.Context(), deactivation(dora, "works"))
	run(t, err, nil)
	return &desk{people, t, stored, proven}
}

// prepare lets emil prepare the calls in some areas.
func (d *desk) prepare(areas ...wire.Area) switches.Confirmation {
	d.t.Helper()
	prepared, err := d.Prepare(d.t.Context(), calls, areas, justNow(emil))
	run(d.t, err, nil)
	return switches.Confirmation{
		By: justNow(emil), Feature: voice, Challenge: prepared.ID, WarningHash: prepared.WarningHash,
		Phrase: prepared.Phrase, Reason: "the customers want to call us", Jurisdictions: []string{"EE"},
	}
}

// refused fails the test unless an error is a refusal that the evidence chain has as well.
func (d *desk) refused(err error, code string, why switches.Refusal) {
	d.t.Helper()
	if codeOf(err) != "k18."+code {
		d.t.Fatalf("error %v, expected %s", err, code)
	}
	last := d.chain.entries[len(d.chain.entries)-1]
	if last.Kind != switches.Refused || last.Refusal != why || last.Feature != voice {
		d.t.Fatalf("last entry %+v, expected the refusal %s", last.Entry, why)
	}
}

// isOn reports whether the calls are on in the area works.
func (d *desk) isOn() bool { return d.store.states()[voice+"@works"] == switches.On }

// codeOf returns the code of an error that people get.
func codeOf(err error) string {
	if found, known := problem.As(err); known {
		return found.Code
	}
	return ""
}

// justNow returns somebody who has signed in a moment ago.
func justNow(person wire.Pseudonym) switches.Administrator {
	return switches.Administrator{Person: person, SignedIn: time.Now()}
}

func TestTheWarningSaysWhatThePersonHasToKnow(t *testing.T) {
	desk := open(t, false)
	prepared, err := desk.Prepare(t.Context(), calls, []wire.Area{"works", "trade"}, justNow(emil))
	run(t, err, nil)
	for _, part := range []string{
		"Voice calls", voice, "trade, works", "Calls are refused.", "telephone law", "consent to a recording",
		deactivation(dora).Reason, "responsible",
	} {
		if !strings.Contains(prepared.Warning, part) {
			t.Errorf("the warning does not say %q:\n%s", part, prepared.Warning)
		}
	}
	if prepared.Phrase != "activate front.voice in 2 areas" || prepared.SecondPerson ||
		prepared.WarningHash != wire.SHA256([]byte(prepared.Warning)) || len(prepared.LastDeactivation) != 1 {
		t.Errorf("prepared %+v", prepared)
	}
	if desk.isOn() {
		t.Error("the preparation alone has switched the feature on")
	}
}

func TestAFeatureIsSwitchedOnByAConfirmation(t *testing.T) {
	desk := open(t, false)
	given := desk.prepare("works", "trade")
	result, err := desk.Confirm(t.Context(), given)
	run(t, err, nil)
	if result.Progress != switches.Confirmed || len(result.State) != 2 {
		t.Fatalf("result %+v", result)
	}
	for _, record := range result.State {
		if record.State != switches.On || record.ChangedBy != emil || record.Reason != given.Reason {
			t.Errorf("record %+v", record)
		}
	}
	last := desk.chain.entries[len(desk.chain.entries)-1]
	if last.Kind != switches.Activated || last.WarningHash != given.WarningHash ||
		last.ReasonHash != wire.SHA256([]byte(given.Reason)) ||
		!slices.Equal(last.Jurisdictions, given.Jurisdictions) {
		t.Errorf("entry %+v", last.Entry)
	}
}

func TestWhatDoesNotCountAsAConfirmation(t *testing.T) {
	before := time.Now().Add(-6 * time.Minute)
	type change func(given *switches.Confirmation)
	for why, wrongly := range map[switches.Refusal]change{
		"sign_in_age":  func(given *switches.Confirmation) { given.By.SignedIn = before },
		"person":       func(given *switches.Confirmation) { given.By = justNow(dora) },
		"phrase":       func(given *switches.Confirmation) { given.Phrase += " " },
		"warning_hash": func(given *switches.Confirmation) { given.WarningHash = "sha256:00" },
	} {
		desk, code := open(t, false), "invalid.confirmation"
		if why == "sign_in_age" {
			code = "forbidden.sign_in_age"
		}
		given := desk.prepare("works")
		wrong := given
		wrongly(&wrong)
		for range 2 {
			_, err := desk.Confirm(t.Context(), wrong)
			desk.refused(err, code, why)
		}
		if desk.isOn() {
			t.Fatalf("%s: the feature is on", why)
		}
		_, err := desk.Confirm(t.Context(), given)
		run(t, err, nil)
	}
	desk := open(t, false)
	late := switches.Administrator{Person: emil, SignedIn: before}
	_, err := desk.Prepare(t.Context(), calls, []wire.Area{"works"}, late)
	desk.refused(err, "forbidden.sign_in_age", "sign_in_age")
	if len(desk.store.challenges) != 0 {
		t.Error("somebody with an old sign-in has prepared an activation")
	}
}

func TestAnActivationEnds(t *testing.T) {
	desk := open(t, false)
	refusedThrice, used, late := desk.prepare("works"), desk.prepare("trade"), desk.prepare("office")
	wrong := refusedThrice
	wrong.Phrase = "yes"
	for range 3 {
		_, err := desk.Confirm(t.Context(), wrong)
		desk.refused(err, "invalid.confirmation", "phrase")
	}
	_, err := desk.Confirm(t.Context(), used)
	run(t, err, nil)
	expired := desk.store.challenges[late.Challenge]
	expired.Expires = wire.At(time.Now().Add(-time.Second))
	desk.store.challenges[late.Challenge] = expired
	before := len(desk.store.changes)
	for name, given := range map[string]switches.Confirmation{
		"refused three times": refusedThrice, "used": used, "expired": late,
	} {
		t.Log(name)
		_, err := desk.Confirm(t.Context(), given)
		desk.refused(err, "conflict.challenge_ended", "expired")
	}
	if len(desk.store.changes) != before {
		t.Error("an activation that has ended was confirmed")
	}
}

func TestASecondPersonHasToAgree(t *testing.T) {
	desk := open(t, true)
	given := desk.prepare("works")
	second := given
	second.By, second.Phrase, second.Reason, second.Jurisdictions = justNow(dora), "", "", nil
	if _, err := desk.ConfirmSecond(t.Context(), second); codeOf(err) != "k18.invalid.not_found" {
		t.Errorf("the second before the first: %v", err)
	}
	result, err := desk.Confirm(t.Context(), given)
	run(t, err, nil)
	if result.Progress != switches.Waiting || len(result.State) != 0 || desk.isOn() ||
		time.Until(result.Expires.Time) < 23*time.Hour {
		t.Fatalf("after the first person %+v", result)
	}
	waiting, err := desk.Waiting(t.Context(), voice, "works")
	run(t, err, nil)
	if len(waiting) != 1 || waiting[0].Reason != given.Reason || waiting[0].PreparedBy != emil ||
		wire.SHA256([]byte(waiting[0].Warning)) != given.WarningHash {
		t.Fatalf("what the second person sees: %+v", waiting)
	}
	alone := second
	alone.By = justNow(emil)
	_, err = desk.ConfirmSecond(t.Context(), alone)
	desk.refused(err, "invalid.confirmation", "person")
	result, err = desk.ConfirmSecond(t.Context(), second)
	run(t, err, nil)
	if len(result.State) != 1 || result.State[0].State != switches.On || result.State[0].ChangedBy != emil ||
		result.State[0].ConfirmedBy != dora || result.State[0].Reason != given.Reason {
		t.Errorf("after the second person %+v", result)
	}
}

func TestNobodyConfirmsWhatDoesNotExist(t *testing.T) {
	desk := open(t, false)
	given := desk.prepare("works")
	elsewhere, unknown := given, given
	elsewhere.Feature, unknown.Challenge = agents, wire.NewID()
	for _, wrong := range []switches.Confirmation{elsewhere, unknown} {
		_, err := desk.Confirm(t.Context(), wrong)
		_, missing := desk.AreasOf(t.Context(), wrong.Feature, wrong.Challenge)
		if codeOf(err) != "k18.invalid.not_found" || codeOf(missing) != "k18.invalid.not_found" {
			t.Errorf("%s of %s: %v, %v", wrong.Challenge, wrong.Feature, err, missing)
		}
	}
	areas, err := desk.AreasOf(t.Context(), voice, given.Challenge)
	run(t, err, nil)
	if !slices.Equal(areas, []wire.Area{"works"}) {
		t.Errorf("areas %v", areas)
	}
}

func TestNoStepWithoutProof(t *testing.T) {
	desk := open(t, false)
	given := desk.prepare("works")
	desk.chain.silent = true
	_, err := desk.Confirm(t.Context(), given)
	run(t, err, errLost)
	wrong := given
	wrong.Phrase = "yes"
	_, err = desk.Confirm(t.Context(), wrong)
	run(t, err, errLost)
	_, err = desk.Prepare(t.Context(), calls, []wire.Area{"trade"}, justNow(emil))
	run(t, err, errLost)
	kept := desk.store.challenges
	if len(kept) != 1 || kept[given.Challenge].Refusals != 0 || desk.isOn() {
		t.Errorf("activations %+v", kept)
	}
}
