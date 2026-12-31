// Requests about versions and admissions, as the tests send them.

package main

import (
	"maps"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// members are those of a JSON object.
type members = map[string]any

// ofAgent returns the manifest of an agent with some members changed.
func ofAgent(changes members) members {
	made := members{
		"description": "Answers questions about orders", "instructions": "Answer from the sources only.",
		"models": []string{"large-3"}, "data_classes": []string{"internal"}, "autonomy": "assist",
		"rule_of_two": []string{"sensitive_data"},
	}
	maps.Copy(made, changes)
	return made
}

// ofWorkflow returns the manifest of a workflow with some members changed.
func ofWorkflow(changes members) members {
	made := members{
		"name": "onboarding", "version": "1.0.0", "purpose": "answer-question",
		"steps": []members{{"id": "pause", "kind": "wait", "duration": "P1D"}},
	}
	maps.Copy(made, changes)
	return made
}

// versionOf returns a request for a version with some members changed.
func versionOf(number string, manifest, changes members) members {
	made := members{"version": number, "manifest": manifest}
	maps.Copy(made, changes)
	return made
}

// addVersion registers a version and returns the code of an error.
func (s *stage) addVersion(by wire.Pseudonym, id wire.ID, wanted members) string {
	s.t.Helper()
	return s.do(request{by: by, operation: "registerVersion", entry: id, body: wanted}, nil)
}

// ofClient returns the manifest of an agent that runs outside the platform.
func ofClient() members {
	return members{
		"description": "Assistant on the desk", "provider": "Example Inc.", "client_id": "desk",
		"tools": []string{"ask", "search"}, "data_classes": []string{"public"},
	}
}

// ofModel returns the manifest of a model that may receive public and internal data.
func ofModel() members {
	return members{
		"description": "For long texts", "provider": "example", "location": "eu",
		"data_classes": []string{"public", "internal"},
	}
}

// modelWith registers a model of the owner with some versions; the owner is their author.
func (s *stage) modelWith(changes members, numbers ...string) registry.Entry {
	s.t.Helper()
	wanted := model("large-3")
	maps.Copy(wanted, changes)
	made := s.register(wanted)
	for _, number := range numbers {
		if code := s.addVersion(owner, made.ID, versionOf(number, ofModel(), nil)); code != "" {
			s.t.Fatalf("version %s: %s", number, code)
		}
	}
	return made
}

// asking returns a request for an admission in the area works; changes overwrite its members.
func asking(by wire.Pseudonym, of registry.Entry, number string, changes members) request {
	wanted := members{"entry": of.ID, "version": number, "area": "works", "limits": members{}}
	maps.Copy(wanted, changes)
	return request{by: by, operation: "requestAdmission", body: wanted}
}

// deciding returns a decision; changes overwrite its members.
func deciding(by wire.Pseudonym, id wire.ID, changes members) request {
	said := members{"decision": "admit", "reason": "It is needed for the reports"}
	maps.Copy(said, changes)
	return request{by: by, operation: "decideAdmission", admission: id, body: said}
}

// admitted lets the deputy ask for the admission of a version, and the reviewer admit it.
func (s *stage) admitted(of registry.Entry, number string) registry.Admission {
	s.t.Helper()
	var made registry.Admission
	s.must(asking(deputy, of, number, nil), &made)
	s.must(deciding(reviewer, made.ID, nil), &made)
	return made
}

// admission reads an admission as an auditor.
func (s *stage) admission(id wire.ID) registry.Admission {
	s.t.Helper()
	var found registry.Admission
	s.must(request{by: auditor, operation: "getAdmission", admission: id}, &found)
	return found
}

// day returns a day some days from now.
func day(days int) string { return registry.DayOf(time.Now().AddDate(0, 0, days)).String() }
