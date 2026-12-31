// Tests of what K09 hands over and erases when a person asks for it (K09 LLD 3.7).

package main

import (
	"maps"
	"net/url"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/adapters/requests"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/api"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

// office is a desk at which K17 asks, over a real event transport.
type office struct {
	*shelf

	k17 *privacytest.K17
}

func opens(t *testing.T) *office {
	t.Helper()
	made := &office{}
	made.shelf = deskWith(t, func(around *stage) {
		carrier := eventstest.Start(t, around.Installation, privacytest.Publisher, transport.Unit{
			Workload: "k09", Publishes: api.Events,
			Follows: []transport.Follow{{Provider: privacy.Events, Subject: privacy.Subject}},
		})
		made.k17 = privacytest.Start(t, around.Installation, carrier, "k09")
		maps.Copy(around.settings, carrier.Settings())
		maps.Copy(around.settings, made.k17.Settings())
		around.settings["TELEMETRY_INTERVAL"] = "1s"
	})
	return made
}

// ownedBy lets an item belong to a person, who is not the only one to read it.
func ownedBy(person wire.Pseudonym) func(*knowledge.Object, *knowledge.Rights) {
	return func(_ *knowledge.Object, rights *knowledge.Rights) { rights.Owner = person }
}

// objects returns the objects that belong to a person.
func (o *office) objects(t *testing.T, person wire.Pseudonym) (all []wire.ID) {
	t.Helper()
	found, err := o.records.Personal(t.Context(), person, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, each := range found {
		if !each.Statement {
			all = append(all, each.ID)
		}
	}
	return all
}

func TestK09KeepsTheRulesOfHolders(t *testing.T) {
	o := opens(t)
	privacytest.Check(t, o.Installation, o.Collector, o.k17, privacytest.Component{
		Workload: "k09", Address: o.address, Contract: api.Retrieval, Report: o.unit.Report, LeavesOpen: true,
		Give: func(_ *testing.T, person wire.Pseudonym) { o.put("A letter.", ownedBy(person)) },
		Has:  func(t *testing.T, person wire.Pseudonym) bool { return len(o.objects(t, person)) > 0 },
	})
}

// export fetches everything there is for a request, as K17 does.
func (o *office) export(request wire.ID) (all []requests.Record) {
	o.t.Helper()
	calls := o.from("k17", nil)
	input := client.Input{Path: map[string]string{"request": string(request)}, Query: url.Values{}}
	for {
		var page requests.Export
		calls.must(privacy.Purpose, "exportRecords", input, &page)
		all = append(all, page.Records...)
		if page.Next == "" {
			return all
		}
		input.Query.Set("after", string(page.Next))
	}
}

// A person gets a list of what belongs to them, page by page, and what they have written. Of a statement of
// somebody else they get what they have said about it.
func TestAPersonGetsWhatK09HasAboutThem(t *testing.T) {
	o := opens(t)
	_, passage := o.put("Trips are free.", shared)
	var wanted []wire.ID
	for range 21 {
		object, _ := o.put("A letter.", ownedBy(employee))
		wanted = append(wanted, object)
	}
	var own, foreign retrieval.Statement
	o.writer(employee).must(learning, "createStatement", saying("Nobody pays.", nil, passage), &own)
	o.writer(colleague).must(learning, "createStatement", saying("Trips cost nothing.", nil, passage), &foreign)
	o.writer(employee).must(learning, "reviewStatement", reviewing(foreign.ID, knowledge.Reviewed, "I agree."), nil)
	request := o.k17.Open(t, privacy.Access, employee)
	if said := o.k17.Confirmed(t, request, 1); said.Result != "done" || said.Note == "" {
		t.Errorf("confirmed is %+v", said)
	}
	found := o.export(request)
	if len(found) != 23 {
		t.Fatalf("handed over are %d records: %+v", len(found), found)
	}
	size := len("A letter.")
	for index, each := range found[:21] {
		same(t, each, requests.Record{
			ID: wanted[index], Kind: "object", Area: area, Source: "files", MediaType: "text/plain", Size: &size,
			Description: knowledge.Description{Title: "Travel rules", Link: "https://files.example.org/travel"},
		})
		if each.Modified.IsZero() {
			t.Errorf("nobody learns how old %s is", each.ID)
		}
	}
	same(t, found[21], requests.Record{
		ID: own.ID, Kind: "statement", Area: area, Space: "handbook", Status: own.Status,
		Roles: []string{"author", "owner"}, Text: "Nobody pays.",
	})
	same(t, found[22], requests.Record{
		ID: foreign.ID, Kind: "statement", Area: area, Space: "handbook", Status: knowledge.Reviewed,
		Roles: []string{"reviewer"}, Justification: "I agree.",
	})
}

// same compares a record with the wanted one. The times are those of the test, so they only have to be
// there.
func same(t *testing.T, found, wanted requests.Record) {
	t.Helper()
	if found.Time.IsZero() {
		t.Errorf("%s has no time", found.ID)
	}
	wanted.Time, wanted.Modified = found.Time, found.Modified
	if !reflect.DeepEqual(found, wanted) {
		t.Errorf("handed over is %+v instead of %+v", found, wanted)
	}
}

// erased returns the objects whose deletion is in the evidence chain; all of them are for one request.
func (o *office) erased(t *testing.T, request wire.ID) (all []wire.ID) {
	t.Helper()
	for _, entry := range o.Chain.Entries("w.deletion") {
		fields := decode[deletionEntry](t, entry.Fields)
		if fields.Reason != knowledge.Erasure || fields.Request != request {
			t.Errorf("proven is %+v", fields)
		}
		all = append(all, fields.Original)
	}
	return all
}

// An erasure takes the objects of the person in every area, with a proof for each, and nothing else. Every
// time K09 says what it could not look for.
func TestAnErasureTakesWhatBelongsToThePerson(t *testing.T) {
	o := opens(t)
	own, trip := o.put("Trips are free.", ownedBy(employee))
	elsewhere, _ := o.put("Trips are long.", func(item *knowledge.Object, rights *knowledge.Rights) {
		item.Area, rights.Owner = "legal", employee
	})
	kept, passage := o.put("Trips are few.", ownedBy(colleague))
	var ended, stays retrieval.Statement
	o.writer(employee).must(learning, "createStatement", saying("Nobody pays.", nil, trip), &ended)
	o.writer(employee).must(learning, "createStatement", saying("Few travel.", nil, passage), &stays)
	request := o.k17.Open(t, privacy.Erasure, employee)
	said := o.k17.Confirmed(t, request, 1)
	if said.Result != "partial" || said.Note == "" || len(said.Evidence) != 2 || len(said.Objects) != 0 {
		t.Errorf("confirmed is %+v", said)
	}
	if erased := o.erased(t, request); !slices.Equal(erased, []wire.ID{own, elsewhere}) {
		t.Errorf("erased are %v", erased)
	}
	if left := o.objects(t, employee); len(left) != 0 {
		t.Errorf("the person still has %v", left)
	}
	if left := o.objects(t, colleague); !slices.Equal(left, []wire.ID{kept}) {
		t.Errorf("the colleague has %v", left)
	}
	found, err := o.records.Statements(t.Context(), []wire.ID{ended.ID, stays.ID})
	if err != nil {
		t.Fatal(err)
	}
	first, second := found[ended.ID], found[stays.ID]
	if first.Status != knowledge.Invalid || !first.Erased() || !second.Status.InForce() || second.Erased() {
		t.Errorf("the statements are %+v and %+v", first, second)
	}
}
