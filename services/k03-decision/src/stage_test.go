// The stage of the tests: the running unit with a real database and the stand-ins of the trust kernel.
// What K02 knows about people comes from a directory of the test, because the stand-in for K02 only
// issues tokens, what K04 has admitted from a register (registry_test.go), and which operator features
// are on from the stand-in for K18.

package main

import (
	"context"
	"encoding/json/v2"
	"maps"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-features/featurestest"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	anna wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	bob  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
	dora wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp46"

	answering = "answer-question"
	// nobody is an address without anybody behind it.
	nobody = "127.0.0.1:1"
	// patience bounds how long something may take that happens beside a call.
	patience = 10 * time.Second
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// directory is what K02 knows about people, by the member names of its contract.
type directory struct {
	catalogue *problem.Catalogue

	mu     sync.Mutex
	people map[wire.Pseudonym]map[string]any
	// named is what K02 says only when somebody asks for it by its name.
	named   map[reference]any
	failure string
}

// reference names something that belongs to a principal or an agent, e.g. a delegation.
type reference struct {
	principal   wire.Pseudonym
	kind, value string
}

// newDirectory serves what K02 knows about three people and returns it with its address. Anna belongs to
// a team and to the people who may stop agents, Bob to nothing, and Dora reviews.
func newDirectory(t *testing.T, kernel *trusttest.Kernel) (*directory, string) {
	t.Helper()
	made := &directory{
		catalogue: servicetest.Catalogue(t, "k02"),
		named:     map[reference]any{},
		people: map[wire.Pseudonym]map[string]any{
			anna: {"state": "active", "areas": []string{"default"}, "groups": []string{"g-team", "halt-operators"}},
			bob:  {"state": "active", "areas": []string{"default"}, "groups": []string{}},
			dora: {"state": "active", "areas": []string{"default", "sales"}, "groups": []string{"auditors"}},
		},
	}
	return made, kernel.Serve("k02", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k02"),
		Provided: []server.Provided{{
			Contract: tokens.Contract, Handlers: server.Handlers{"getFacts": made.getFacts},
		}},
	})
}

// getFacts answers the operation of the same name.
func (d *directory) getFacts(_ context.Context, request *server.Request) (*server.Answer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failure != "" {
		return nil, d.catalogue.New(d.failure)
	}
	id := request.Path["principal"]
	found, known := d.people[wire.Pseudonym(id)]
	if !known {
		return nil, d.catalogue.New("invalid.not_found")
	}
	answer := map[string]any{"principal": id, "kind": "person", "as_of": wire.Now()}
	maps.Copy(answer, found)
	for kind := range request.Query {
		if known := d.named[reference{wire.Pseudonym(id), kind, request.Query.Get(kind)}]; known != nil {
			answer[kind] = known
		}
	}
	return server.JSON(http.StatusOK, answer), nil
}

// fail lets every question fail with a reason; an empty one ends that.
func (d *directory) fail(reason string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failure = reason
}

// add makes somebody known.
func (d *directory) add(id wire.Pseudonym, known map[string]any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.people[id] = known
}

// change sets one member of the facts about a person.
func (d *directory) change(id wire.Pseudonym, name string, value any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.people[id][name] = value
}

// give sets what K02 says about something that belongs to a principal or an agent.
func (d *directory) give(id wire.Pseudonym, kind, value string, known map[string]any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.named[reference{id, kind, value}] = known
}

// stage is the running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t         *testing.T
	unit      *trusttest.Unit
	address   string
	directory *directory
	register  *register
	// switches has every operator feature switched off at first.
	switches *featurestest.Switches
	settings map[string]string
}

// start runs the unit with an empty database. Without other settings there is no event transport, and
// the unit has to do without it.
func start(t *testing.T, kernel *trusttest.Kernel, settings map[string]string) *stage {
	t.Helper()
	made := &stage{Kernel: kernel, t: t, settings: storetest.Settings(t, kernel.Installation)}
	made.directory, made.settings["FACTS_ADDRESS"] = newDirectory(t, kernel)
	made.register, made.settings["K04_ADDRESS"] = newRegister(t, kernel)
	made.switches = featurestest.New(t, kernel.Installation)
	maps.Copy(made.settings, made.switches.Settings())
	made.settings["EVENTS_ADDRESS"] = nobody
	maps.Copy(made.settings, settings)
	return made.another()
}

// another runs one more instance of the unit with the same database and the same neighbours.
func (s *stage) another() *stage {
	s.t.Helper()
	made := *s
	made.unit = s.Start(component(), s.settings)
	made.address = made.unit.Address()
	return &made
}

// calls returns a client of the unit for a component that has the token of somebody.
func (s *stage) calls(caller string, claims callctx.Token) *client.Client {
	return s.Client(caller, decision.Provider(s.address), s.Issuer.Session(claims))
}

// asks returns what the crossings ask K03 with, for K09 and a person.
func (s *stage) asks(person wire.Pseudonym) *decision.Client {
	return decision.NewClient(s.calls("k09", callctx.Token{Subject: person}), servicetest.Catalogue(s.t, "k09"))
}

// halted asks until the unit refuses to decide, because it hears of a halt a moment after K14 has
// ordered it, and returns the code. No decision may be in the evidence that nobody got.
func (s *stage) halted() string {
	s.t.Helper()
	asks := s.asks(anna)
	question := decision.Question{Action: "read", Resource: document("doc-1", "g-team")}
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		before := len(s.Chain.Entries("f.access"))
		_, err := asks.Decide(under(s.t, answering), question)
		if err == nil {
			continue
		}
		if len(s.Chain.Entries("f.access")) != before {
			s.t.Error("a decision is in the evidence that nobody got")
		}
		if received, answered := client.Received(err); answered {
			return received.Code
		}
		s.t.Fatal(err)
	}
	return "no halt"
}

// entry returns the fields of the only entry of a type.
func (s *stage) entry(kind string) map[string]any {
	s.t.Helper()
	return fieldsOf(s.t, s.Chain.Only(s.t, kind))
}

// fieldsOf returns the fields of an entry.
func fieldsOf(t *testing.T, entry trusttest.Entry) map[string]any {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal(entry.Fields, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

// under returns the context of a call for a purpose.
func under(t *testing.T, purpose string) context.Context {
	t.Helper()
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall(purpose))
	t.Cleanup(cancel)
	return ctx
}

// document is a document that a group may read.
func document(id, group string) decision.Resource {
	return decision.Resource{Type: "Document", ID: id, Attributes: map[string]any{
		"area": "default", "data_class": "internal", "source": "files",
		"readers": []string{group}, "reader_persons": []string{},
	}}
}
