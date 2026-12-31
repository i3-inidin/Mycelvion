// Tests of the operations as K01 uses them (K15 LLD 4.4).

package main

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/api"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/tests/standin"
)

// dora looks after the quality.
const dora wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp43"

// seen is what K01 gets about a run.
type seen struct {
	ID      wire.ID          `json:"id"`
	Reason  string           `json:"reason"`
	State   string           `json:"state"`
	Error   string           `json:"error"`
	Ended   string           `json:"ended"`
	Results []judging.Result `json:"results"`
	// Faults is nil when the answer does not have them.
	Faults *[]wrong `json:"faults"`
}

// wrong is what K01 gets about a fault.
type wrong struct {
	Case   string  `json:"case"`
	Person string  `json:"person"`
	Reason string  `json:"reason"`
	Run    wire.ID `json:"run"`
}

// aim is what K01 gets about a target.
type aim struct {
	TestSet string   `json:"test_set"`
	Metric  string   `json:"metric"`
	Value   *float64 `json:"value"`
	Met     *bool    `json:"met"`
	Run     wire.ID  `json:"quality_run"`
}

// desk is K01 with somebody who is signed in to an area.
type desk struct {
	*client.Client

	t *testing.T
}

// quiet lets no run begin by itself.
func quiet(made *parts) { made.settings.Schedule.Begun = time.Now() }

// desk returns K01 for Dora in an area. She may do everything there.
func (s *stage) desk(started *trusttest.Unit, area wire.Area) *desk {
	s.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.Subject == dora && strings.HasPrefix(asked.Action, "quality.") &&
			asked.Resource.Type == "QualityScope"
	})
	return s.of(started, dora, area)
}

// of returns K01 for a person in an area.
func (s *stage) of(started *trusttest.Unit, person wire.Pseudonym, area wire.Area) *desk {
	provider := client.Provider{Workload: "k15", Address: started.Address(), Contract: api.Quality}
	session := s.Issuer.Session(callctx.Token{Subject: person, Area: area})
	return &desk{s.Client("k01", provider, session), s.t}
}

// ask sends a request and returns the code with which the unit refuses it, or an empty text.
func (d *desk) ask(operation string, input client.Input, answer any) string {
	d.t.Helper()
	_, err := d.Call(servicetest.Run(d.t), operation, input, answer)
	if received, answered := client.Received(err); answered {
		return strings.TrimPrefix(received.Code, "k15.")
	}
	if err != nil {
		d.t.Fatal(err)
	}
	return ""
}

// wants asks for a run of a test set.
func wants(testSet string) client.Input {
	return client.Input{Body: map[string]string{"test_set": testSet}}
}

// named names a run.
func named(run wire.ID) client.Input {
	return client.Input{Path: map[string]string{"quality_run": string(run)}}
}

// keep keeps a run that has failed.
func (s *stage) keep(area wire.Area, testSet string) wire.ID {
	s.t.Helper()
	run := running.Run{
		ID: wire.NewID(), TestSet: testSet, Version: "1", Area: area, Platform: "1.4.0", Reason: running.Nightly,
		State: running.Running, Questions: 1, Started: time.Now(),
	}
	if err := s.records.Begin(s.t.Context(), run); err != nil {
		s.t.Fatal(err)
	}
	run.State, run.Ended, run.Error = running.Failed, time.Now(), "k05.halted.halt"
	if err := s.records.Fail(s.t.Context(), run); err != nil {
		s.t.Fatal(err)
	}
	return run.ID
}

func TestOnlyWhomK03LetsSeesAndStartsRuns(t *testing.T) {
	s := prepare(t)
	started := s.start(quiet)
	run := s.keep("default", handbook)
	s.desk(started, "default")
	anna := s.of(started, people["employee"], "default")
	for operation, input := range map[string]client.Input{
		"listQualityRuns": {}, "getTargets": {}, "getQualityRun": named(run), "startQualityRun": wants(handbook),
	} {
		if code := anna.ask(operation, input, nil); code != "forbidden.denied" {
			t.Errorf("%s: %q", operation, code)
		}
	}
	var actions []string
	for _, asked := range s.Rules.Asked() {
		actions = append(actions, fmt.Sprintf("%s %s %v", asked.Action, asked.Resource.ID, asked.Resource.Attributes))
	}
	slices.Sort(actions)
	reading := "quality.read default map[area:default]"
	if !slices.Equal(actions, []string{"quality.manage default map[area:default]", reading, reading, reading}) {
		t.Errorf("K03 was asked about %q", actions)
	}
	if last := s.last(); last.ID != run {
		t.Errorf("a run has begun: %+v", last)
	}
}

func TestRunsComeInPagesTheNewestFirst(t *testing.T) {
	s := prepare(t)
	k01 := s.desk(s.start(quiet), "default")
	first, second := s.keep("default", handbook), s.keep("default", "products")
	s.keep("sales", handbook)
	third := s.keep("default", handbook)
	for _, step := range []struct {
		query url.Values
		want  []wire.ID
	}{
		{nil, []wire.ID{third, second, first}},
		{url.Values{"limit": {"2"}}, []wire.ID{third, second}},
		{url.Values{"limit": {"2"}, "before": {string(second)}}, []wire.ID{first}},
		{url.Values{"test_set": {handbook}}, []wire.ID{third, first}},
		{url.Values{"test_set": {"nothing"}}, nil},
	} {
		var runs []seen
		code := k01.ask("listQualityRuns", client.Input{Query: step.query}, &runs)
		var got []wire.ID
		for _, run := range runs {
			got = append(got, run.ID)
			if run.State != "failed" || run.Error != "k05.halted.halt" || run.Ended == "" || run.Faults != nil {
				t.Errorf("a run is %+v", run)
			}
		}
		if code != "" || !slices.Equal(got, step.want) {
			t.Errorf("%v: %q instead of %q, %q", step.query, got, step.want, code)
		}
	}
}

func TestARunShowsWhatWentWrongInIt(t *testing.T) {
	s := prepare(t)
	s.assistant.Reply(func(asked standin.Asked) standin.Reply {
		if strings.Contains(asked.Question, "vacation") {
			return standin.Abstained(s.entries[0], "no_evidence")
		}
		return s.answer(asked)
	})
	started, run := s.complete()
	k01 := s.desk(started, "default")
	var shown seen
	if code := k01.ask("getQualityRun", named(run.ID), &shown); code != "" {
		t.Fatal(code)
	}
	if shown.State != "completed" || shown.Reason != "update" || !slices.Equal(shown.Results, run.Results) {
		t.Errorf("the run is %+v", shown)
	}
	want := []wrong{{"vacation", "employee", "abstained", s.assistant.Asked()[0].Run}}
	if shown.Faults == nil || !slices.Equal(*shown.Faults, want) {
		t.Errorf("wrong was %+v", shown.Faults)
	}
	if code := s.desk(started, "sales").ask("getQualityRun", named(run.ID), nil); code != "invalid.not_found" {
		t.Errorf("in another area: %q", code)
	}
}

func TestTargetsShowTheLastCompletedRun(t *testing.T) {
	s := prepare(t)
	started, run := s.complete()
	s.keep("default", handbook)
	k01 := s.desk(started, "default")
	var aims []aim
	if code := k01.ask("getTargets", client.Input{}, &aims); code != "" || len(aims) != 9 {
		t.Fatalf("the targets are %+v, %q", aims, code)
	}
	for _, each := range aims {
		if each.TestSet != handbook || each.Value == nil || each.Met == nil || !*each.Met || each.Run != run.ID {
			t.Errorf("%s is %+v", each.Metric, each)
		}
	}
	if code := s.desk(started, "sales").ask("getTargets", client.Input{}, &aims); code != "" || len(aims) > 0 {
		t.Errorf("in another area the targets are %+v, %q", aims, code)
	}
}

func TestTargetsAreThereBeforeTheFirstRun(t *testing.T) {
	s := prepare(t)
	k01 := s.desk(s.start(quiet), "default")
	var aims []aim
	if code := k01.ask("getTargets", client.Input{}, &aims); code != "" || len(aims) != 9 {
		t.Fatalf("the targets are %+v, %q", aims, code)
	}
	for _, each := range aims {
		if each.Value != nil || each.Met != nil || each.Run != "" {
			t.Errorf("%s is %+v", each.Metric, each)
		}
	}
}

func TestAPersonStartsARunByHand(t *testing.T) {
	s := prepare(t)
	hold := make(chan struct{})
	s.assistant.Reply(func(asked standin.Asked) standin.Reply {
		<-hold
		return s.answer(asked)
	})
	started := s.start(s.signedIn, quiet)
	k01 := s.desk(started, "default")
	var begun seen
	if code := k01.ask("startQualityRun", wants(handbook), &begun); code != "" {
		t.Fatal(code)
	}
	again := k01.ask("startQualityRun", wants(handbook), nil)
	close(hold)
	if again != "conflict.running" {
		t.Errorf("a second run: %q", again)
	}
	if begun.State != "running" || begun.Reason != "manual" || begun.Results != nil || begun.Faults != nil {
		t.Errorf("started was %+v", begun)
	}
	started.Log.Attribute(t, "a quality run is complete", "outcome")
	if run := s.last(); run.ID != begun.ID || run.State != running.Completed || run.Reason != running.Manual {
		t.Errorf("the run is %+v", run)
	}
	if code := k01.ask("startQualityRun", wants("products"), nil); code != "invalid.not_found" {
		t.Errorf("an unknown test set: %q", code)
	}
	elsewhere := s.desk(started, "sales").ask("startQualityRun", wants(handbook), nil)
	if elsewhere != "invalid.not_found" {
		t.Errorf("a test set of another area: %q", elsewhere)
	}
}
