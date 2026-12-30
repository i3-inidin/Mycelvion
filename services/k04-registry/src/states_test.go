// Tests of what happens to admissions after the decision (K04 LLD 2.2 and 3).

package main

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// changing returns a request to change the state of an admission; changes overwrite its members.
func changing(by wire.Pseudonym, id wire.ID, state registry.AdmissionState, changes members) request {
	said := members{"state": state, "reason": "Its answers are wrong"}
	maps.Copy(said, changes)
	return request{by: by, operation: "changeAdmissionState", admission: id, body: said}
}

// addedVersion registers a version of a model and returns the answer.
func (s *stage) addedVersion(by wire.Pseudonym, of registry.Entry, number string, changes members) registry.Version {
	s.t.Helper()
	manifest := ofModel()
	maps.Copy(manifest, changes)
	var made registry.Version
	s.must(request{
		by: by, operation: "registerVersion", entry: of.ID, body: versionOf(number, manifest, nil),
	}, &made)
	return made
}

func TestASuspendedAdmissionComesBackThroughASecondPerson(t *testing.T) {
	stage, listener := startWithEvents(t)
	made := stage.admitted(stage.modelWith(nil, "1.0.0"), "1.0.0")
	incident := wire.NewID()
	stage.must(changing(owner, made.ID, registry.Suspended, members{"incident": incident}), &made)
	if made.State != registry.Suspended || made.Reason != "Its answers are wrong" || made.Incident != incident {
		t.Errorf("suspended: %+v", made)
	}
	for who, want := range map[wire.Pseudonym]string{
		owner: "forbidden.self_admission", deputy: "forbidden.self_admission",
		auditor: "forbidden.denied", colleague: "invalid.not_found",
	} {
		if code := stage.do(changing(who, made.ID, registry.Admitted, nil), nil); code != want {
			t.Errorf("%s restores it: %q", who, code)
		}
	}
	var restored registry.Admission
	stage.must(changing(admin, made.ID, registry.Admitted, nil), &restored)
	if restored.State != registry.Admitted || restored.Reviewer != admin || restored.Incident != "" {
		t.Errorf("restored: %+v", restored)
	}
	var changes, incidents []string
	for _, proof := range stage.Chain.Entries("k04.admission") {
		changes = append(changes, proofValue(t, proof, "change"))
		incidents = append(incidents, proofValue(t, proof, "incident"))
	}
	if fmt.Sprint(changes) != "[proposed admitted suspended restored]" || incidents[2] != string(incident) {
		t.Errorf("proofs %v, incidents %v", changes, incidents)
	}
	stage.wait("all events", func() bool { return len(listener.data(t, "k04.admission.changed")) == 4 })
	var states []any
	for _, told := range listener.data(t, "k04.admission.changed") {
		states = append(states, told["state"])
	}
	if fmt.Sprint(states) != "[proposed admitted suspended admitted]" {
		t.Errorf("events %v", states)
	}
}

func TestWhatEndsAnAdmissionAndWhatDoesNot(t *testing.T) {
	stage := start(t, nil)
	large := stage.modelWith(nil, "1.0.0")
	var made registry.Admission
	stage.must(asking(deputy, large, "1.0.0", nil), &made)
	try := func(when string, who wire.Pseudonym, state registry.AdmissionState, want string) {
		t.Helper()
		if code := stage.do(changing(who, made.ID, state, nil), nil); code != want {
			t.Errorf("%s: %s to %s: %q", when, who, state, code)
		}
	}
	try("proposed", owner, registry.Suspended, "conflict.state")
	try("proposed", reviewer, registry.Admitted, "conflict.state")
	try("proposed", auditor, registry.Revoked, "forbidden.denied")
	try("proposed", colleague, registry.Revoked, "invalid.not_found")
	try("proposed", deputy, registry.Revoked, "")
	made = stage.admitted(large, "1.0.0")
	try("admitted", admin, registry.Admitted, "conflict.state")
	try("admitted", owner, registry.Revalidation, "unavailable.not_built")
	try("admitted", reviewer, registry.Suspended, "")
	try("suspended", owner, registry.Suspended, "conflict.state")
	try("suspended", owner, registry.Revoked, "")
	for _, state := range []registry.AdmissionState{registry.Suspended, registry.Revoked, registry.Admitted} {
		try("revoked", reviewer, state, "conflict.state")
	}
}

func TestAPatchVersionTakesOverWhatIsAdmitted(t *testing.T) {
	stage := start(t, nil)
	large := stage.modelWith(members{"area": "installation", "responsible": outsider}, "1.0.0")
	narrow := members{"limits": members{"data_classes": []string{"public"}}, "valid_until": day(40)}
	var works, trade registry.Admission
	stage.must(asking(owner, large, "1.0.0", narrow), &works)
	stage.must(deciding(reviewer, works.ID, nil), &works)
	stage.must(asking(outsider, large, "1.0.0", members{"area": "trade"}), &trade)
	stage.must(deciding(foreigner, trade.ID, nil), &trade)

	version := stage.addedVersion(owner, large, "1.0.1", members{"description": "For very long texts"})
	slices.Sort(version.InheritedIn)
	if !slices.Equal(version.InheritedIn, []wire.Area{"trade", "works"}) {
		t.Fatalf("inherited in %v", version.InheritedIn)
	}
	var found []registry.Admission
	stage.must(request{by: auditor, operation: "listAdmissions"}, &found)
	if len(found) != 2 || found[0].State != registry.Superseded || found[1].State != registry.Admitted {
		t.Fatalf("admissions %+v", found)
	}
	heir := found[1]
	if heir.InheritedFrom != works.ID || heir.Until != works.Until || !reflect.DeepEqual(heir.Limits, works.Limits) ||
		heir.Hash != version.Hash || heir.RequestedBy != owner || heir.Reviewer != "" {
		t.Errorf("heir %+v of %+v", heir, works)
	}
	proof := stage.Chain.Entries("k04.admission")
	if last := proof[len(proof)-1]; proofValue(t, last, "change") != "inherited" ||
		proofValue(t, last, "inherited_from") != string(trade.ID) {
		t.Errorf("last proof %s", last.Fields)
	}
}

func TestWhatAPatchVersionDoesNotTakeOver(t *testing.T) {
	stage := start(t, nil)
	large := stage.modelWith(nil, "1.0.0")
	made := stage.admitted(large, "1.0.0")
	for _, one := range []struct {
		why, number string
		changes     members
	}{
		{"other rights", "1.0.2", members{"location": "other"}},
		{"the version before it has other rights", "1.0.3", nil},
		{"no patch version", "1.1.0", nil},
	} {
		if version := stage.addedVersion(owner, large, one.number, one.changes); version.InheritedIn != nil {
			t.Errorf("%s: inherited in %v", one.why, version.InheritedIn)
		}
	}
	if found := stage.admission(made.ID); found.State != registry.Admitted {
		t.Errorf("state %s", found.State)
	}
	stage.must(changing(owner, made.ID, registry.Suspended, nil), nil)
	if version := stage.addedVersion(owner, large, "1.0.1", nil); version.InheritedIn != nil {
		t.Errorf("a suspended admission is inherited in %v", version.InheritedIn)
	}
}
