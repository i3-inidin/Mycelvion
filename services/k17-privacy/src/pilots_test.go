// Tests of the pilot mode of an area (K17 LLD 5).

package main

import (
	"encoding/json/v2"
	"fmt"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/pilot"
)

// pilotOf returns the pilot mode as somebody sees it.
func (s *stage) pilotOf(person wire.Pseudonym) (found pilot.Pilot) {
	s.t.Helper()
	if code := s.call(person, "getPilot", client.Input{}, &found); code != "" {
		s.t.Fatalf("the pilot: %s", code)
	}
	return found
}

// setsPilot sets the pilot mode for somebody and returns the code of a refusal.
func (s *stage) setsPilot(person wire.Pseudonym, body map[string]any, wanted pilot.State) string {
	s.t.Helper()
	var found pilot.Pilot
	code := s.call(person, "setPilot", client.Input{Body: body}, &found)
	if code == "" && (found.State != wanted || s.pilotOf(person).State != wanted) {
		s.t.Errorf("the pilot is %s instead of %s", found.State, wanted)
	}
	return code
}

// trial is the body for a pilot from a time on, for some days.
func trial(start time.Time, days int) map[string]any {
	return map[string]any{
		"enabled": true, "groups": []string{"g-second", "g-first"}, "start": wire.At(start),
		"end": wire.At(start.AddDate(0, 0, days)),
	}
}

// configured returns what the evidence chain has about settings: who has changed them and how.
func (s *stage) configured() (found []string) {
	s.t.Helper()
	for _, each := range s.Chain.Entries("k17.configuration") {
		var fields struct {
			Object string    `json:"object"`
			Change string    `json:"change"`
			Hash   wire.Hash `json:"config_hash"`
		}
		if err := json.Unmarshal(each.Fields, &fields); err != nil || fields.Hash == "" || each.Area == "" {
			s.t.Errorf("entry %s of the area %q: %v", each.Fields, each.Area, err)
		}
		found = append(found, fmt.Sprintf("%s %s %t", fields.Object, fields.Change, each.Principal == dora))
	}
	return found
}

// A pilot goes through its states by itself, but only somebody with the right ends it.
func TestAPilotIsSetAndEnded(t *testing.T) {
	s := start(t)
	begin := s.now().Add(time.Hour)
	if found := s.pilotOf(mia); found.State != pilot.Off || found.Enabled {
		t.Errorf("before: %+v", found)
	}
	for range 2 {
		if code := s.setsPilot(dora, trial(begin, 30), pilot.Planned); code != "" {
			t.Fatal(code)
		}
	}
	found := s.pilotOf(mia)
	if fmt.Sprint(found.Groups) != "[g-first g-second]" || !found.Start.Equal(begin) || !found.Enabled {
		t.Errorf("pilot %+v", found)
	}
	if elsewhere := s.pilotOf(olga); elsewhere.State != pilot.Off {
		t.Errorf("in another area: %+v", elsewhere)
	}
	s.pass(2 * time.Hour)
	if found := s.pilotOf(mia); found.State != pilot.Running {
		t.Errorf("after the start: %+v", found)
	}
	s.pass(31 * 24 * time.Hour)
	s.notice("pilots: over, and nobody has ended them: 1", true)
	if found := s.pilotOf(mia); found.State != pilot.Over || !found.Enabled {
		t.Errorf("after the end: %+v", found)
	}
	if code := s.setsPilot(dora, trial(begin, 60), pilot.Running); code != "" {
		t.Fatal(code)
	}
	s.notice("pilots", false)
	if code := s.setsPilot(dora, map[string]any{"enabled": false}, pilot.Off); code != "" {
		t.Fatal(code)
	}
	expected := "[pilot enabled true pilot changed true pilot disabled true]"
	if entries := fmt.Sprint(s.configured()); entries != expected {
		t.Errorf("evidence %s", entries)
	}
}

// What cannot be proven or does not fit does not change the pilot.
func TestNotEveryPilotIsSet(t *testing.T) {
	s := start(t)
	begin := s.now()
	if code := s.setsPilot(mia, trial(begin, 30), ""); code != "forbidden.denied" {
		t.Errorf("without the right: %q", code)
	}
	for name, body := range map[string]map[string]any{
		"without groups":          {"enabled": true, "start": wire.At(begin), "end": wire.At(begin.Add(time.Hour))},
		"an end before the start": trial(begin, -1),
		"off with an end":         {"enabled": false, "end": wire.At(begin)},
	} {
		if code := s.setsPilot(dora, body, ""); code != "invalid.request" {
			t.Errorf("%s: %q", name, code)
		}
	}
	for _, operation := range []string{"getPilot", "setPilot"} {
		input := client.Input{}
		if operation == "setPilot" {
			input.Body = trial(begin, 30)
		}
		if code := s.send(s.agentOf(dora), "audit", operation, input, nil); code != "forbidden.denied" {
			t.Errorf("%s by an agent: %q", operation, code)
		}
	}
	s.Chain.Fail("halted.provider")
	if code := s.setsPilot(dora, trial(begin, 30), pilot.Running); code != "halted.evidence" {
		t.Errorf("without the evidence chain: %q", code)
	}
	if found := s.pilotOf(dora); found.State != pilot.Off {
		t.Errorf("pilot %+v", found)
	}
}
