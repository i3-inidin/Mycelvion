// Tests of the fact sheet and the records of processing (K17 LLD 4.2), with a stand-in for the catalogue
// of K10. The catalogues of K03 are those that are shipped.

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/setup"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/facts"
)

// contact is whom the operator of the tests has named.
const contact = "Data protection, room 12"

// models is the catalogue of K10. It answers nothing before a test asks for it, so that the other tests do
// not see a fact sheet.
type models struct {
	address string

	mu        sync.Mutex
	failure   string
	providers []map[string]any
	entries   []map[string]any
	// asked has who has read it with which purpose.
	asked map[string]bool
}

// startModels starts the stand-in with one provider that is used and one that is withdrawn.
func startModels(t *testing.T, kernel *trusttest.Kernel) *models {
	t.Helper()
	made := &models{failure: "halted.provider", asked: map[string]bool{}, providers: []map[string]any{
		{"id": "example", "family": "mistral", "endpoint": "https://models.example.org", "location": "eu",
			"no_training": true, "retention_days": 30},
		{"id": "former", "family": "gemini", "endpoint": "https://former.example.org", "location": "other",
			"state": "withdrawn"},
	}, entries: []map[string]any{entry("example/large", "example", "available"),
		entry("example/old", "example", "withdrawn"), entry("former/one", "former", "available")}}
	catalogue := servicetest.Catalogue(t, "k10")
	answer := func(found func() []map[string]any) server.Handler {
		return func(_ context.Context, request *server.Request) (*server.Answer, error) {
			made.mu.Lock()
			defer made.mu.Unlock()
			if made.failure != "" {
				return nil, catalogue.New(made.failure)
			}
			call := request.Call
			made.asked[fmt.Sprintf("%s %s %t", call.Caller, call.Purpose, call.Token != nil)] = true
			return server.JSON(http.StatusOK, slices.Clone(found())), nil
		}
	}
	made.address = kernel.Serve("k10", server.Settings{
		Catalogue: catalogue, Verifier: kernel.Issuer.Verifier("k10"),
		Provided: []server.Provided{{Contract: setup.Contract, Handlers: server.Handlers{
			"listProviders": answer(func() []map[string]any { return made.providers }),
			"listModels":    answer(func() []map[string]any { return made.entries }),
		}}},
	})
	return made
}

// entry returns a model as the catalogue has it.
func entry(id, provider, state string) map[string]any {
	return map[string]any{
		"id": id, "provider": provider, "state": state, "capabilities": []string{"text"}, "context_window": 128000,
		"prices": map[string]any{"input_per_mtok_cents": 200}, "data_classes_proposed": []string{"internal", "public"},
	}
}

// fail lets the catalogue fail with a reason; an empty one ends that.
func (m *models) fail(reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failure = reason
}

// add adds a model.
func (m *models) add(id, provider string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(slices.Clone(m.entries), entry(id, provider, "available"))
}

// asJSON asks for the fact sheet in the form for K01.
var asJSON = client.Input{Query: url.Values{"format": {"json"}}}

// sheet returns the fact sheet as a person reads it.
func (s *stage) sheet(person wire.Pseudonym) facts.Published {
	s.t.Helper()
	var found facts.Published
	if code := s.call(person, "getFactSheet", asJSON, &found); code != "" {
		s.t.Fatalf("the fact sheet: %s", code)
	}
	return found
}

// proven checks that the evidence chain and the event have the hash of the first sheet, and that nobody is
// named for it.
func (s *stage) proven(sheet facts.Published) {
	s.t.Helper()
	content, err := sheet.Content()
	if err != nil || wire.SHA256(content) != sheet.Hash {
		s.t.Errorf("the hash %s is not that of the content: %v", sheet.Hash, err)
	}
	written := s.Chain.Only(s.t, "k17.configuration")
	fields := fmt.Sprintf(`{"change":"changed","config_hash":%q,"object":"fact_sheet"}`, sheet.Hash)
	if canonical(s.t, written.Fields) != fields || written.Principal != "" {
		s.t.Errorf("entry %s of %q", written.Fields, written.Principal)
	}
	s.expect(fmt.Sprintf(`k17.fact-sheet.changed {"hash":%q}`, sheet.Hash))
}

// Everybody reads the same sheet, and K10 has to answer before there is one.
func TestEverybodyReadsTheFactSheet(t *testing.T) {
	s := start(t)
	if code := s.call(mia, "getFactSheet", asJSON, nil); code != "halted.provider" {
		t.Errorf("a sheet without its sources: %q", code)
	}
	s.models.fail("")
	found := s.sheet(mia)
	if len(found.Providers) != 1 || len(found.Providers[0].Models) != 1 || found.Contact != contact {
		t.Fatalf("sheet %+v", found)
	}
	model := found.Providers[0].Models[0]
	if model.ID != "example/large" || !slices.Equal(model.DataClasses, []string{"public", "internal"}) {
		t.Errorf("model %+v", model)
	}
	for _, holder := range []string{"k05", "k19"} {
		if !slices.ContainsFunc(found.Holders, func(each facts.Place) bool { return each.Component == holder }) {
			t.Errorf("the sheet does not say that %s keeps data of people", holder)
		}
	}
	s.proven(found)
	if s.sheet(olga).Hash != found.Hash {
		t.Error("somebody in another area reads another sheet")
	}
	s.models.mu.Lock()
	defer s.models.mu.Unlock()
	if len(s.models.asked) != 1 || !s.models.asked["k17 system.model-catalogue false"] {
		t.Errorf("K10 is asked by %v", s.models.asked)
	}
}

// The sheet follows the configuration. While a source or the evidence chain does not answer, it stays with
// the time of its last comparison.
func TestTheSheetFollowsTheConfiguration(t *testing.T) {
	s := start(t)
	s.models.fail("")
	first := s.sheet(mia)
	s.pass(time.Hour)
	s.wait("another comparison", func() bool { return s.sheet(mia).Checked.After(first.Checked.Time) })
	if again := s.sheet(mia); again.Hash != first.Hash || !again.Changed.Equal(first.Changed.Time) {
		t.Errorf("nothing has changed, and yet the sheet is %s of %s", again.Hash, again.Changed)
	}
	s.Chain.Fail("halted.provider")
	s.models.add("example/new", "example")
	s.notice("comparisons of the fact sheet: they wait", true)
	if s.sheet(mia).Hash != first.Hash {
		t.Error("another sheet without an entry in the evidence chain")
	}
	s.Chain.Fail("")
	s.wait("another sheet", func() bool { return s.sheet(mia).Hash != first.Hash })
	second := s.sheet(mia)
	if len(second.Providers[0].Models) != 2 || !second.Changed.After(first.Changed.Time) {
		t.Errorf("sheet %+v", second)
	}
	s.expect(fmt.Sprintf(`k17.fact-sheet.changed {"hash":%q}`, first.Hash),
		fmt.Sprintf(`k17.fact-sheet.changed {"hash":%q}`, second.Hash))
	s.models.fail("halted.provider")
	s.notice("comparisons of the fact sheet: they wait", true)
	s.pass(time.Hour)
	if last := s.sheet(mia); last.Hash != second.Hash || !last.Checked.Equal(second.Checked.Time) {
		t.Errorf("compared without K10 at %s", last.Checked)
	}
	s.models.fail("")
	s.notice("comparisons of the fact sheet", false)
}

func TestRecordsAreForDataProtectionAndReview(t *testing.T) {
	s := start(t)
	s.models.fail("")
	if code := s.call(mia, "getRecords", client.Input{}, nil); code != "forbidden.denied" {
		t.Errorf("records for everybody: %q", code)
	}
	var found []facts.Record
	if code := s.call(dora, "getRecords", client.Input{}, &found); code != "" {
		t.Fatal(code)
	}
	place := slices.IndexFunc(found, func(each facts.Record) bool { return each.Purpose == "answer-question" })
	if place < 0 {
		t.Fatalf("no record for questions in %+v", found)
	}
	record, recipients := found[place], []facts.Recipient{{Provider: "example", Location: "eu"}}
	if !slices.Equal(record.Recipients, recipients) || record.LegalBasis == "" || record.RetentionDays == nil {
		t.Errorf("record %+v", record)
	}
}

func TestTheFactSheetIsAText(t *testing.T) {
	s := start(t)
	s.models.fail("")
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall("audit"))
	defer cancel()
	answer, err := s.person(mia).Call(ctx, "getFactSheet", client.Input{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{"# What this installation is set up to do", "**example** (mistral)", contact} {
		if !strings.Contains(string(answer.Body), wanted) {
			t.Errorf("the text does not say %q:\n%s", wanted, answer.Body)
		}
	}
	asPDF := client.Input{Query: url.Values{"format": {"pdf"}}}
	if code := s.call(mia, "getFactSheet", asPDF, nil); code != "unavailable.not_built" {
		t.Errorf("as PDF: %q", code)
	}
	for _, operation := range []string{"getFactSheet", "getRecords"} {
		if code := s.send(s.agentOf(dora), "audit", operation, client.Input{}, nil); code != "forbidden.denied" {
			t.Errorf("%s by an agent: %q", operation, code)
		}
		code := s.send(s.person(dora), "answer-question", operation, client.Input{}, nil)
		if code != "forbidden.denied" {
			t.Errorf("%s for another purpose: %q", operation, code)
		}
	}
}
