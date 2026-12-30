// Tests of the packages of action types that applications bring with them (K04 LLD 2.1).

package main

import (
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// ofApp returns the manifest of an application with a package that has a namespace.
func ofApp(namespace string) members {
	return members{
		"description": "Time sheets", "system": "Example HR", "package": members{
			"package": "absences", "version": "1.0.0", "namespace": namespace,
			"target_kinds": []members{{"kind": namespace + ".leave", "data_class": "internal"}},
			"types": members{namespace + ".request-leave": members{
				"mode": "write", "tool_class": "A", "target_kind": namespace + ".leave", "token_lifetime_s": 60,
				"parameters": members{"type": "object", "properties": members{}, "additionalProperties": false},
				"routes":     []members{{"method": "POST", "path": "/requests", "content_type": "application/json"}},
			}},
		},
	}
}

// proposedApp registers an application of somebody in their area, with a namespace, and asks for its
// admission.
func (s *stage) proposedApp(by wire.Pseudonym, subject, namespace string) (registry.Entry, registry.Admission) {
	s.t.Helper()
	wanted := entry(registry.App, members{
		"subject": subject, "area": areas[by], "owner": by, "responsible": by,
	})
	var made registry.Entry
	s.must(request{by: by, operation: "registerEntry", body: wanted}, &made)
	return made, s.proposedVersion(by, made, "1.0.0", namespace)
}

// proposedVersion registers a version of an application and asks for its admission.
func (s *stage) proposedVersion(
	by wire.Pseudonym, of registry.Entry, number, namespace string,
) registry.Admission {
	s.t.Helper()
	if code := s.addVersion(by, of.ID, versionOf(number, ofApp(namespace), nil)); code != "" {
		s.t.Fatalf("version %s: %s", number, code)
	}
	var asked registry.Admission
	s.must(asking(by, of, number, members{"area": areas[by]}), &asked)
	return asked
}

// Two applications have the same namespace, and their reviewers decide at the same moment, each in an
// area of their own.
func TestANamespaceBelongsToOneApplication(t *testing.T) {
	stage := start(t, map[string]string{"KINDS": "app"})
	people := [2]struct{ owner, reviewer wire.Pseudonym }{{owner, reviewer}, {outsider, foreigner}}
	var apps [2]registry.Entry
	var asked [2]registry.Admission
	for index, who := range people {
		apps[index], asked[index] = stage.proposedApp(who.owner, "example-hr", "hr")
	}
	var codes [2]string
	var both sync.WaitGroup
	for index, who := range people {
		both.Go(func() { codes[index] = stage.do(deciding(who.reviewer, asked[index].ID, nil), nil) })
	}
	both.Wait()
	first := 0
	if codes[0] != "" {
		first = 1
	}
	second := 1 - first
	if codes[first] != "" || codes[second] != "conflict.namespace_taken" {
		t.Fatalf("answers %q", codes)
	}
	try := func(when string, wanted request, want string) {
		t.Helper()
		if code := stage.do(wanted, nil); code != want {
			t.Errorf("%s: %q", when, code)
		}
	}

	next := stage.proposedVersion(people[first].owner, apps[first], "2.0.0", "hr")
	try("a new version of the same application", deciding(people[first].reviewer, next.ID, nil), "")
	try("a suspension", changing(people[first].owner, next.ID, registry.Suspended, nil), "")
	again := deciding(people[second].reviewer, asked[second].ID, nil)
	try("the namespace of a suspended application", again, "conflict.namespace_taken")
	try("the end of the first application", changing(people[first].owner, next.ID, registry.Revoked, nil), "")
	try("a namespace that is free again", again, "")

	_, other := stage.proposedApp(people[first].owner, "example-erp", "erp")
	try("another namespace", deciding(people[first].reviewer, other.ID, nil), "")
}
