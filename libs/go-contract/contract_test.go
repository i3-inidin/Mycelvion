// Tests with two real contracts: the evidence chain (OpenAPI) and the events of the kill switch.

package contract

import (
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

func load(t *testing.T, name string) *Contract {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS("testdata/generated"), name+".json")
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

func TestMatchFindsOperationAndParameters(t *testing.T) {
	evidence := load(t, "k13.evidence.v1")
	if evidence.Component() != "k13" || evidence.Name != "k13.evidence.v1" {
		t.Errorf("contract %s of %s", evidence.Name, evidence.Component())
	}
	for _, operation := range evidence.Operations() {
		path := strings.NewReplacer("{", "", "}", "").Replace(operation.Path)
		found, _, ok := evidence.Match(operation.Method, path)
		if !ok || found.ID != operation.ID {
			t.Errorf("%s %s does not lead to %s", operation.Method, path, operation.ID)
		}
		if operation.Callers() == External {
			t.Errorf("%s has an unknown caller class: %v", operation.ID, operation.Security)
		}
	}
	if _, _, ok := evidence.Match(http.MethodGet, "/v1/unknown"); ok {
		t.Error("an unknown path is found")
	}
	if _, _, ok := evidence.Match(http.MethodDelete, "/v1/entries"); ok {
		t.Error("evidence can be deleted")
	}
}

func TestConsumers(t *testing.T) {
	list := &Contract{consumers: []string{"k01", "k09-connectors"}}
	operation := &Operation{contract: list}
	for workload, allowed := range map[string]bool{
		"k01": true, "k01-web": true, "k09-connector-graph": true, "k09": false, "k02": false,
		"k01-front": false, "k01-voice": false, "k01-voice-sip": false,
	} {
		if operation.AllowsCaller(workload) != allowed {
			t.Errorf("%s: allowed is %v", workload, !allowed)
		}
	}
	outward := &Operation{contract: list, Consumers: []string{"k01-front", "k01-voices"}}
	if !outward.AllowsCaller("k01-front") || !outward.AllowsCaller("k01-voice-sip") ||
		outward.AllowsCaller("k01-voice") || outward.AllowsCaller("k01") {
		t.Error("a unit that is reached from outside is not in the list by its own name only")
	}
	own := &Operation{contract: list, Consumers: []string{"k17"}}
	if own.AllowsCaller("k01") || !own.AllowsCaller("k17") {
		t.Error("the operation's own consumers do not count instead of the contract's")
	}
	if !(&Operation{contract: &Contract{consumers: []string{"all"}}}).AllowsCaller("k01-front") {
		t.Error("a contract for all refuses k01-front")
	}
}

func TestAComponentOffersOnlyWhatItPassesOn(t *testing.T) {
	evidence := load(t, "k13.evidence.v1")
	derived := evidence.Derive(func(copied *Operation) bool {
		copied.Path, copied.Security = "/k13"+copied.Path, [][]string{{"session"}}
		return copied.ID == "writeEntry"
	})
	offered, _, found := derived.Match(http.MethodPost, "/k13/v1/entries")
	if !found || offered.ID != "writeEntry" || offered.Callers() != External || len(derived.Operations()) != 1 {
		t.Fatalf("offered %+v", offered)
	}
	if _, err := offered.CheckRequest(jsonType, []byte(`{"type":1}`)); err == nil {
		t.Error("the copy takes a request that does not match the contract")
	}
	original, _, found := evidence.Match(http.MethodPost, "/v1/entries")
	if !found || original.Callers() == External || original.Contract() != evidence || offered.Contract() != derived {
		t.Errorf("the original is now %+v", original)
	}
}

func TestStreamCarriesOnlyTheEventsOfTheContract(t *testing.T) {
	stream, _, ok := load(t, "k14.halt.v1").Match(http.MethodGet, "/v1/state/stream")
	if !ok {
		t.Fatal("no operation for the stream of the halt state")
	}
	state := `{"version":7,"issued":"2026-12-30T10:00:00.000Z","halts":[]}`
	if err := stream.CheckEvent("state", []byte(state)); err != nil {
		t.Errorf("a state is refused: %v", err)
	}
	if err := stream.CheckEvent("state", []byte(`{"version":7}`)); err == nil {
		t.Error("a state without its halts is accepted")
	}
	if err := stream.CheckEvent("states", []byte(state)); err == nil {
		t.Error("an event outside the contract is accepted")
	}
}

// Somebody acts upon the entries of these types, so the name of a component does not stand for all of its units.
func TestExactTypesNameTheirUnits(t *testing.T) {
	catalogue := load(t, "k13.event-types.v1")
	for name, writers := range map[string][2]string{
		"w.deletion":       {"k09-ingest", "k09-connector-files"},
		"k18.feature":      {"k18-features", "k18"},
		"k05.conversation": {"k05", "k05-other"},
		"f.answer":         {"k05", "k05-other"},
		"f.model":          {"k10", "k10-adapter"},
		"k14.release":      {"k14", "k14-other"},
	} {
		kind, known := catalogue.EvidenceType(name)
		if !known || !kind.Exact || !kind.AllowsWriter(writers[0]) || kind.AllowsWriter(writers[1]) {
			t.Errorf("the writers of %s are not exact: %+v", name, kind)
		}
	}
}

func TestEvidenceTypesAcceptIdentifiersOnly(t *testing.T) {
	catalogue := load(t, "k13.event-types.v1")
	access, known := catalogue.EvidenceType("f.access")
	if !known || !access.AllowsWriter("k03") || access.AllowsWriter("k05") || access.Retention != "standard" {
		t.Fatalf("type f.access: %+v", access)
	}
	for fields, valid := range map[string]bool{
		`{}`: true,
		`{"decision":"allowed","rule":"k03:default.own.write@5","policy_version":"1.4.0a1"}`: true,
		`{"resource":"k09:site-17/doc/4711@3","step":6}`:                                     true,
		`{"decision":"maybe"}`:                       false,
		`{"because":"no right"}`:                     false,
		`{"resource":"Jane Example"}`:                false,
		`{"resource":"jane@example.com"}`:            false,
		`{"policy_version":"see mail to jane"}`:      false,
		`{"policy_version":"jane@example.com"}`:      false,
		`{"rules":["default.org.read","two words"]}`: false,
		`{"delegation":"0193c9a1"}`:                  false,
		`{"step":"6"}`:                               false,
		`{"decision":"allowed","decision":"denied"}`: false,
	} {
		if err := access.CheckFields([]byte(fields)); (err == nil) != valid {
			t.Errorf("%s: %v", fields, err)
		}
	}
	if err := access.CheckPersonal([]byte(`{"approver":"p-1"}`)); err == nil {
		t.Error("a type without personal fields takes some")
	}
	approval, _ := catalogue.EvidenceType("h.approval")
	if err := approval.CheckPersonal([]byte(`{"approver":"Jane Example"}`)); err != nil {
		t.Errorf("personal text: %v", err)
	}
	if refused, known := catalogue.EvidenceType("system.refused"); !known || !refused.AllowsWriter("k21") {
		t.Error("not every component can record a refusal")
	}
	if _, known := catalogue.EvidenceType("f.unknown"); known {
		t.Error("an unknown type is known")
	}
}

func TestRequestFaultsNameFieldsWithoutValues(t *testing.T) {
	evidence := load(t, "k13.evidence.v1")
	operation, _, ok := evidence.Match(http.MethodPost, "/v1/entries")
	if !ok {
		t.Fatal("no operation to append an entry")
	}
	for name, body := range map[string]string{
		"empty object":  `{}`,
		"wrong type":    `{"type": 7, "secret-value": "Alice"}`,
		"double member": `{"type": "a.b.v1", "type": "c.d.v1"}`,
		"no JSON":       `{"type"`,
		"list":          `[]`,
	} {
		_, err := operation.CheckRequest("application/json", []byte(body))
		var fault *Fault
		if !errors.As(err, &fault) {
			t.Errorf("%s: got %v, want a fault", name, err)
			continue
		}
		if strings.Contains(err.Error(), "Alice") {
			t.Errorf("%s: the fault holds a value: %v", name, err)
		}
	}
	if _, err := operation.CheckRequest("text/plain", []byte("x")); err == nil {
		t.Error("a content type outside the contract is accepted")
	}
	if _, err := operation.CheckRequest("", nil); err == nil {
		t.Error("a missing body is accepted")
	}
}

func TestResponsesOutsideTheContractAreFaults(t *testing.T) {
	evidence := load(t, "k13.evidence.v1")
	operation, _, ok := evidence.Match(http.MethodPost, "/v1/entries")
	if !ok {
		t.Fatal("no operation to append an entry")
	}
	if err := operation.CheckResponse(418, "application/json", []byte(`{}`)); err == nil {
		t.Error("an unknown status is accepted")
	}
	if err := operation.CheckResponse(201, "application/json", []byte(`{"sequence":"x"}`)); err == nil {
		t.Error("an answer of another form is accepted")
	}
	if err := operation.CheckResponse(501, "application/problem+json", []byte(`{}`)); err != nil {
		t.Errorf("a problem is refused: %v", err)
	}
}

func TestOnlyAFileCanBeEmpty(t *testing.T) {
	operation := &Operation{Responses: map[string]map[string]string{
		"200": {fileType: "File"}, "201": {"application/json": "Thing"}, "204": {},
	}}
	for status, valid := range map[int]bool{200: true, 201: false, 204: true} {
		if err := operation.CheckResponse(status, "", nil); (err == nil) != valid {
			t.Errorf("an empty answer with status %d: %v", status, err)
		}
	}
	if err := operation.CheckResponse(204, fileType, []byte("x")); err == nil {
		t.Error("a file is accepted where nothing is expected")
	}
}

func TestParametersAreReadInTheirType(t *testing.T) {
	operation := &Operation{
		ID:       "sample",
		segments: strings.Split("/v1/things/{id}", "/"),
		Parameters: []Parameter{
			{Name: "id", In: "path", Required: true, Schema: "text"},
			{Name: "limit", In: "query", Schema: "number"},
			{Name: "kind", In: "query", Schema: "list"},
		},
	}
	sample, err := Load([]byte(`{"contract": "k99.sample.v1", "version": "1", "consumers": [],
		"operations": [{"id": "x", "method": "GET", "path": "/x", "responses": {}, "parameters": [
			{"name": "a", "in": "query", "schema": "text"}, {"name": "b", "in": "query", "schema": "number"},
			{"name": "c", "in": "query", "schema": "list"}]}],
		"schemas": {"$defs": {
			"text": {"type": "string", "pattern": "^[a-z]+$"},
			"number": {"type": "integer", "maximum": 10},
			"list": {"type": "array", "items": {"enum": ["p", "q"]}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	operation.contract = sample
	for query, valid := range map[string]bool{
		"":                         true,
		"limit=10&kind=p&kind=q":   true,
		"kind=q":                   true,
		"unknown=1":                true,
		"limit=11":                 false,
		"limit=ten":                false,
		"kind=r":                   false,
		"limit=1&limit=2":          false,
		"limit=1%20OR%201%3D1&x=y": false,
	} {
		values, err := url.ParseQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		err = operation.CheckParameters(map[string]string{"id": "abc"}, values, nil)
		if (err == nil) != valid {
			t.Errorf("%q: %v", query, err)
		}
	}
	if err := operation.CheckParameters(map[string]string{"id": "ABC"}, nil, nil); err == nil {
		t.Error("a malformed path parameter is accepted")
	}
	address, err := operation.URL(map[string]string{"id": "a/b"}, url.Values{"limit": {"3"}})
	if err != nil || address != "/v1/things/a%2Fb?limit=3" {
		t.Errorf("address %q, %v", address, err)
	}
	if _, err := operation.URL(nil, nil); err == nil {
		t.Error("an address without its path parameter is built")
	}
}

func TestEvents(t *testing.T) {
	events := load(t, "k14.events.v1")
	if len(events.Events()) == 0 {
		t.Fatal("no events in the contract")
	}
	for _, name := range events.Events() {
		event, found := events.Event(name)
		if !found || event.Subject == "" {
			t.Errorf("event %s has no subject", name)
			continue
		}
		if err := event.Check([]byte(`{"unexpected": true}`)); err == nil {
			t.Errorf("event %s accepts any object", name)
		}
		if !event.AllowsConsumer("k19-token") || event.AllowsConsumer("k09-ingest") {
			t.Errorf("event %s has other consumers than its contract", name)
		}
	}
}
