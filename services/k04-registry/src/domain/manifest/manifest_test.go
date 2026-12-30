package manifest_test

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/manifest"
)

// members are those of a manifest.
type members = map[string]any

const skillText = "---\nname: write-letters\ndescription: Letters in the style of the house\n---\nBe brief.\n"

// The smallest manifest of every kind.
var smallest = map[string]members{
	"agent": {
		"description": "Answers questions about orders", "instructions": "Answer from the sources only.",
		"models": []string{"large-3"}, "data_classes": []string{"internal"}, "autonomy": "assist",
		"rule_of_two": []string{"sensitive_data"},
	},
	"tool": {
		"description": "Mail of the organisation", "protocol": "smtp", "endpoint": "smtp://mail.example.org",
		"tool_class": "B", "action_types": []string{"mail.send"}, "outcome": members{"guarantee": "unverifiable"},
	},
	"skill": {"body": skillText, "scope": "area"},
	"knowledge_space": {
		"description": "Handbook", "data_class": "internal", "writers": "curated",
	},
	"model": {
		"description": "For long texts", "provider": "example", "version": "3", "location": "eu",
		"data_classes": []string{"public", "internal"},
	},
	"app": {"description": "Time sheets", "system": "Example HR", "package": members{
		"package": "absences", "version": "1.0.0", "namespace": "hr",
		"target_kinds": []members{{"kind": "hr.leave", "data_class": "internal"}},
		"types": members{"hr.request-leave": members{
			"mode": "write", "tool_class": "A", "target_kind": "hr.leave", "token_lifetime_s": 60,
			"parameters": members{"type": "object", "properties": members{}, "additionalProperties": false},
			"routes":     []members{{"method": "POST", "path": "/leave-requests", "content_type": "application/json"}},
		}},
	}},
	"workflow": {
		"name": "onboarding", "version": "1.0.0", "purpose": "act-on-behalf",
		"steps": []members{{"id": "pause", "kind": "wait", "duration": "P1D"}},
	},
}

// text returns the smallest manifest of a kind with some members changed; nil takes one away.
func text(t *testing.T, kind string, changes members) []byte {
	t.Helper()
	whole := maps.Clone(smallest[kind])
	maps.Copy(whole, changes)
	maps.DeleteFunc(whole, func(_ string, value any) bool { return value == nil })
	written, err := wire.Canonical(whole)
	if err != nil {
		t.Fatal(err)
	}
	return written
}

// read reads the smallest manifest of a kind with some members changed.
func read(t *testing.T, kind string, changes members) (manifest.Manifest, error) {
	t.Helper()
	return manifest.Read(kind, "human", text(t, kind, changes))
}

func TestEveryKindSaysWhatTheRegistryNeeds(t *testing.T) {
	names := map[string]string{"skill": "write-letters", "workflow": "onboarding"}
	for kind := range smallest {
		found, err := read(t, kind, nil)
		if err != nil {
			t.Errorf("%s: %v", kind, err)
			continue
		}
		if found.Name != names[kind] || (found.Version != "") != (kind == "workflow") {
			t.Errorf("%s calls itself %q %q", kind, found.Name, found.Version)
		}
	}
	for _, kind := range []string{"knowledge_space", "app"} {
		found, err := read(t, kind, nil)
		if err != nil || len(found.DataClasses) != 1 || found.DataClasses[0] != "internal" {
			t.Errorf("data classes of %s: %v, %v", kind, found.DataClasses, err)
		}
	}
}

func TestAManifestThatDoesNotFitItsKindIsRefused(t *testing.T) {
	foreign := maps.Clone(smallest["app"]["package"].(members))
	foreign["target_kinds"] = []members{{"kind": "erp.order", "data_class": "internal"}}
	patterns := maps.Clone(smallest["app"]["package"].(members))
	patterns["scope_patterns"] = []string{"hr.leave/self", "file/team"}
	product := maps.Clone(smallest["app"]["package"].(members))
	product["namespace"] = "mail"
	for name, wrong := range map[string]struct {
		kind    string
		changes members
		says    string
	}{
		"a member nobody knows":        {"agent", members{"priority": 1}, "unknown fields"},
		"a member that is missing":     {"agent", members{"models": nil}, "lacks models"},
		"contacts":                     {"agent", members{"contacts": []string{}}, "unknown fields"},
		"a session of years":           {"agent", members{"max_runtime": "P1Y"}, "max_runtime"},
		"a session of nothing":         {"agent", members{"max_runtime": "PT0S"}, "max_runtime"},
		"personal and organisational":  {"agent", members{"personal": true, "organisational": true}, "manifest"},
		"people without what is done":  {"agent", members{"people_related": true}, "lacks about_people"},
		"about people without saying":  {"agent", members{"about_people": []string{"absence"}}, "about_people"},
		"a skill without front matter": {"skill", members{"body": "Be brief."}, "SKILL.md"},
		"a skill without instructions": {"skill", members{
			"body": strings.TrimSuffix(skillText, "Be brief.\n"),
		}, "SKILL.md"},
		"a skill that says more": {"skill", members{
			"body": strings.Replace(skillText, "\n---\nBe", "\ntools: mail\n---\nBe", 1),
		}, "SKILL.md"},
		"a package of the product":       {"app", members{"package": product}, "belongs to the product"},
		"a package with names of others": {"app", members{"package": foreign}, "erp.order"},
		"a package with foreign rights":  {"app", members{"package": patterns}, "file/team"},
	} {
		_, err := read(t, wrong.kind, wrong.changes)
		var fault *manifest.Fault
		if !errors.As(err, &fault) || fault.AboutPeople || !strings.Contains(fault.Detail, wrong.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNothingRanksOrScoresPeople(t *testing.T) {
	possible := []string{"availability", "absence", "working_time", "stated_wishes"}
	if _, err := read(t, "agent", members{"people_related": true, "about_people": possible}); err != nil {
		t.Errorf("what is possible: %v", err)
	}
	for _, use := range []string{
		"ranking", "scoring", "assessment", "allocation_by_person", "history_statistics", "emotion",
	} {
		for kind, changes := range map[string]members{
			"agent": {"people_related": true, "about_people": []string{"absence", use}},
			"tool":  {"about_people": []string{use}},
		} {
			_, err := read(t, kind, changes)
			var fault *manifest.Fault
			if !errors.As(err, &fault) || !fault.AboutPeople {
				t.Errorf("%s of an %s: %v", use, kind, err)
			}
		}
	}
}
