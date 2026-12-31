// Tests of setting up sources and knowledge spaces (K09 LLD 2.4).

package main

import (
	"maps"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/administration"
)

const operations = "operations"

// handbook is a source as an administrator sets it up, with some members of its own.
func handbook(own map[string]any) client.Input {
	body := map[string]any{
		"name": "handbook", "standard": "git", "connector": "k09-connector-handbook", "area": area,
		"rights_mode": "mapped", "mapping": map[string]any{"*": []string{"staff"}}, "writers": "curated",
	}
	maps.Copy(body, own)
	return client.Input{Header: http.Header{"Idempotency-Key": {string(wire.NewID())}}, Body: body}
}

// rules is a knowledge space as an administrator sets it up, with some members of its own.
func rules(own map[string]any) client.Input {
	body := map[string]any{
		"name": "Rules", "data_class": "internal", "writers": []string{"editors"}, "readers": []string{"all"},
	}
	maps.Copy(body, own)
	return client.Input{Path: map[string]string{"space": "rules"}, Body: body}
}

// proven has the fields of k09.source.
type proven struct {
	Source   wire.ID        `json:"source"`
	Change   string         `json:"change"`
	Standard string         `json:"standard"`
	Mode     knowledge.Mode `json:"rights_mode"`
	Settings wire.Hash      `json:"mapping_hash"`
	Writers  string         `json:"writers"`
}

// told has the data of the event k09.source.state.
type told struct {
	Source wire.ID         `json:"source"`
	State  knowledge.State `json:"state"`
}

func TestASourceIsSetUpOnceWithProofAndEvent(t *testing.T) {
	stage := start(t, "mycelvion.k09.sources")
	person, request := stage.as(administrator, area), handbook(nil)
	var added, again administration.Configured
	person.must(operations, "configureSource", request, &added)
	person.must(operations, "configureSource", request, &again)
	if !reflect.DeepEqual(added, again) {
		t.Errorf("the repeat answers %+v instead of %+v", again, added)
	}
	if added.State != knowledge.Configured || added.Trust != knowledge.TrustInternal || !added.Live {
		t.Errorf("added %+v", added)
	}
	entry := stage.Chain.Only(t, "k09.source")
	fields := decode[proven](t, entry.Fields)
	expected := proven{added.ID, "configured", "git", knowledge.Mapped, fields.Settings, "curated"}
	if entry.Principal != administrator || fields != expected || fields.Settings == "" {
		t.Errorf("entry %+v, %+v", entry, fields)
	}
	var event told
	if stage.expect("k09.source.state", &event); event != (told{added.ID, knowledge.Configured}) {
		t.Errorf("event %+v", event)
	}
	var listed []administration.Configured
	person.must(operations, "listSources", client.Input{}, &listed)
	if len(listed) != 1 || !reflect.DeepEqual(listed[0], added) {
		t.Errorf("listed %+v", listed)
	}
}

func TestAConfigurationThatCannotBeIsRefused(t *testing.T) {
	stage := start(t)
	person := stage.as(administrator, area)
	person.must(operations, "configureSource", handbook(nil), nil)
	for start, own := range map[string]map[string]any{
		"name:":                {"name": "handbook"},
		"connector:":           {"connector": "k09-connector-handbook"},
		"area:":                {"area": "legal"},
		"trust:":               {"writers": "external", "trust": "internal"},
		"space:":               {"space": "nowhere"},
		"labels:":              {"labels": "nobody"},
		"data_class_default:":  {"data_class_default": "personal-special"},
		"max_rights_age:":      {"rights_mode": "taken_over", "idm": "main", "mapping": nil, "max_rights_age": "PT5H"},
		"rights_mode mapped":   {"mapping": nil},
		"rights_mode taken":    {"rights_mode": "taken_over", "mapping": nil},
		"only a source with r": {"rights_mode": "live_only"},
	} {
		request := handbook(map[string]any{"name": "files", "connector": "k09-connector-files"})
		body := request.Body.(map[string]any)
		for member, value := range own {
			if body[member] = value; value == nil {
				delete(body, member)
			}
		}
		refused := person.call(operations, "configureSource", request, nil)
		if refused == nil || refused.Code != "k09.invalid.source" || !strings.HasPrefix(refused.Detail, start) {
			t.Errorf("%s answered with %+v", start, refused)
		}
	}
	if entries := stage.Chain.Entries("k09.source"); len(entries) != 1 {
		t.Errorf("%d entries about sources", len(entries))
	}
}

func TestAChangeKeepsWhatItDoesNotName(t *testing.T) {
	stage := start(t)
	person := stage.as(administrator, area)
	person.must(operations, "configureSpace", rules(nil), nil)
	var source administration.Configured
	person.must(operations, "configureSource", handbook(map[string]any{"space": "rules"}), &source)
	change := func(body map[string]any) administration.Configured {
		t.Helper()
		var changed administration.Configured
		input := client.Input{Path: map[string]string{"source": string(source.ID)}, Body: body}
		person.must(operations, "changeSource", input, &changed)
		return changed
	}
	mapping := map[string][]string{"hr": {"hr-staff"}}
	if changed := change(map[string]any{"mapping": mapping}); !reflect.DeepEqual(changed.Mapping, mapping) ||
		changed.Space != "rules" || changed.Writers != knowledge.Curated {
		t.Errorf("with a new mapping %+v", changed)
	}
	if changed := change(map[string]any{"stopped": true}); changed.State != knowledge.Stopped {
		t.Errorf("stopped %+v", changed)
	}
	change(map[string]any{"stopped": true})
	if changed := change(map[string]any{"stopped": false, "remove": []string{"space"}}); changed.Space != "" ||
		changed.State != knowledge.Configured {
		t.Errorf("started without a space %+v", changed)
	}
	var kinds []string
	for _, entry := range stage.Chain.Entries("k09.source") {
		kinds = append(kinds, decode[proven](t, entry.Fields).Change)
	}
	if !reflect.DeepEqual(kinds, []string{"configured", "mapping_changed", "stopped", "started"}) {
		t.Errorf("entries %v", kinds)
	}
}

func TestAnAdministratorSeesWhatIsMissing(t *testing.T) {
	stage := furnish(t)
	stage.Rules.Allow(func(asked trusttest.Asked) bool { return asked.Action == "knowledge.manage" })
	report := knowledge.Sync{LastFullSync: wire.Now(), LeftOut: 2}
	if err := stage.records.SaveSync(t.Context(), stage.source.ID, report); err != nil {
		t.Fatal(err)
	}
	var listed []administration.Configured
	stage.as(administrator, area).must(operations, "listSources", client.Input{}, &listed)
	if len(listed) != 1 || listed[0].LeftOut != 2 || listed[0].State != knowledge.Ready {
		t.Errorf("listed %+v", listed)
	}
}

func TestOnlyAdministratorsOfTheAreaSetUpItsKnowledge(t *testing.T) {
	stage := start(t)
	var source administration.Configured
	stage.as(administrator, area).must(operations, "configureSource", handbook(nil), &source)
	change := client.Input{
		Path: map[string]string{"source": string(source.ID)}, Body: map[string]any{"stopped": true},
	}

	person := stage.as(employee, area)
	for operation, input := range map[string]client.Input{
		"configureSource": handbook(map[string]any{"name": "other"}), "changeSource": change, "listSources": {},
	} {
		if refused := person.call(operations, operation, input, nil); refused == nil ||
			refused.Code != "k09.forbidden.denied" || refused.Evidence == nil {
			t.Errorf("%s answers an employee with %+v", operation, refused)
		}
	}
	other := stage.as(administrator, "legal")
	if refused := other.call(operations, "changeSource", change, nil); refused == nil ||
		refused.Code != "k09.invalid.not_found" {
		t.Errorf("a source of another area is answered with %+v", refused)
	}
	var listed []administration.Configured
	if other.must(operations, "listSources", client.Input{}, &listed); len(listed) != 0 {
		t.Errorf("another area sees %+v", listed)
	}
}

func TestAKnowledgeSpaceIsCreatedAndChanged(t *testing.T) {
	stage := start(t)
	person := stage.as(administrator, area)
	var created, again, changed knowledge.Space
	person.must(operations, "configureSpace", rules(nil), &created)
	person.must(operations, "configureSpace", rules(nil), &again)
	person.must(operations, "configureSpace", rules(map[string]any{"readers": []string{}}), &changed)
	if !reflect.DeepEqual(created, again) || created.ID != "rules" || created.Area != area ||
		len(changed.Readers) != 0 {
		t.Errorf("created %+v, again %+v, changed %+v", created, again, changed)
	}
	var listed []knowledge.Space
	if person.must(operations, "listSpaces", client.Input{}, &listed); len(listed) != 1 ||
		!reflect.DeepEqual(listed[0], changed) {
		t.Errorf("listed %+v", listed)
	}
	if entries := stage.Chain.Entries("k09.space"); len(entries) != 2 ||
		!strings.Contains(string(entries[1].Fields), `"space":"sales/rules"`) {
		t.Errorf("entries %+v", entries)
	}
	for _, class := range []string{"nobody", "personal-special"} {
		refused := person.call(operations, "configureSpace", rules(map[string]any{"data_class": class}), nil)
		if refused == nil || refused.Code != "k09.invalid.data_class" {
			t.Errorf("class %s is answered with %+v", class, refused)
		}
	}
}

func TestNothingIsSetUpWhileSomethingFails(t *testing.T) {
	stage := start(t)
	person := stage.as(administrator, area)
	expect := func(code string) {
		t.Helper()
		if refused := person.call(operations, "configureSource", handbook(nil), nil); refused == nil ||
			refused.Code != code {
			t.Errorf("answered with %+v instead of %s", refused, code)
		}
	}
	stage.Rules.Fail("halted.provider")
	expect("k09.halted.provider")
	stage.Rules.Fail("")
	stage.Chain.Fail("halted.provider")
	expect("k09.halted.evidence")
	stage.Chain.Fail("")
	storetest.Outage(t, func() { expect("k09.unavailable.provider") })
	var listed []administration.Configured
	knowledgetest.Await(t, "the database", func() bool {
		return person.call(operations, "listSources", client.Input{}, &listed) == nil
	})
	if len(listed) != 0 {
		t.Errorf("something is there: %+v", listed)
	}
}
