// The stage of the tests: the running unit with a real database. K02, K03, K04, K06, K10, K13 and K21 are stand-ins;
// K03 decides by the rules that every installation starts with (contracts/k03-policies).

package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/api"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/tests/standin"
)

// patience is long, because many tests run at the same time.
const patience = time.Minute

// The people of the tests. The owner and the deputy answer for the agents, the auditor may read everything
// in the area works, and the outsider works in the area trade.
const (
	owner     wire.Pseudonym = "p-aaaaaaaaaaaaaaaaaaaaaaaaaa"
	deputy    wire.Pseudonym = "p-bbbbbbbbbbbbbbbbbbbbbbbbbb"
	auditor   wire.Pseudonym = "p-dddddddddddddddddddddddddd"
	colleague wire.Pseudonym = "p-eeeeeeeeeeeeeeeeeeeeeeeeee"
	outsider  wire.Pseudonym = "p-ffffffffffffffffffffffffff"
)

// areas says in which area somebody works.
var areas = map[wire.Pseudonym]wire.Area{
	owner: "works", deputy: "works", auditor: "works", colleague: "works", outsider: "trade",
}

// members are those of a JSON object.
type members = map[string]any

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is a running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t         *testing.T
	unit      *trusttest.Unit
	directory *directory
	runtime   *standin.Runtime
	judge     *standin.Judge
	reports   *standin.Reports
	settings  map[string]string
	// transport are the settings of the event transport, if there is one.
	transport map[string]string
	clients   map[string]*client.Client
}

// start runs the unit with a database, a K04 and a K06 of its own, without an event transport.
func start(t *testing.T) *stage {
	t.Helper()
	return begin(t, trusttest.New(t), map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"})
}

// begin runs the unit with these settings and lets every test of an agent run at once. The first judge is the model
// of the agents.
func begin(t *testing.T, kernel *trusttest.Kernel, more map[string]string) *stage {
	t.Helper()
	made := &stage{Kernel: kernel, t: t, settings: storetest.Settings(t, kernel.Installation)}
	made.Rules.Allow(decide)
	made.settings["JUDGES"] = "large-3,judge-1"
	maps.Copy(made.settings, more)
	made.directory, made.settings["K04_ADDRESS"] = newDirectory(t, kernel)
	made.directory.admit("tool", "crm", "1.0.0", ofOrders("Customers and their orders"))
	made.runtime, made.judge = standin.StartRuntime(t, kernel), standin.StartJudge(t, kernel)
	made.reports = standin.StartReports(t, kernel)
	made.settings["K10_ADDRESS"], made.settings["K21_ADDRESS"] = made.judge.Address, made.reports.Address
	made.settings["K06_ADDRESS"], made.settings["TESTS_AT_ONCE"] = made.runtime.Address, "50"
	made.run()
	return made
}

// run starts an instance of the unit. Everybody talks to it from now on.
func (s *stage) run() {
	s.t.Helper()
	s.unit, s.clients = s.Start(component(), s.settings), map[string]*client.Client{}
	s.runtime.Meet(s.Client("k06", s.provider(), nil))
}

// provider describes the unit for a client.
func (s *stage) provider() client.Provider {
	return client.Provider{Workload: "k08", Address: s.unit.Address(), Contract: api.Builder}
}

// decide says what K03 allows: the owner and the responsible person manage an agent of their area.
func decide(asked trusttest.Asked) bool {
	about := func(name string) string { return fmt.Sprint(asked.Resource.Attributes[name]) }
	who := string(asked.Subject)
	return asked.Action == "registry.manage" && asked.Resource.Type == "RegistryEntry" && asked.Acting == "" &&
		about("area") == string(areas[asked.Subject]) && (about("owner") == who || about("responsible") == who)
}

// request is a call of a person through K01.
type request struct {
	by        wire.Pseudonym
	operation string
	draft     wire.ID
	run       wire.ID
	// revalidation is the one that a request is about.
	revalidation wire.ID
	// about is the case that a question is about.
	about string
	query url.Values
	// key is the Idempotency-Key; every request that changes something has one of its own otherwise.
	key string
	// based is the revision of the draft on which a change is based.
	based int
	body  any
}

// do sends a request, reads the answer into a value and returns the code of an error, without the component.
func (s *stage) do(wanted request, into any) string {
	s.t.Helper()
	call := callctx.NewCall("operations")
	call.Token = &callctx.Token{Subject: wanted.by, Area: areas[wanted.by]}
	ctx, cancel := callctx.With(s.t.Context(), call)
	defer cancel()
	path := map[string]string{
		"draft": string(wanted.draft), "testrun": string(wanted.run), "case": wanted.about,
		"revalidation": string(wanted.revalidation),
	}
	input := client.Input{Path: path, Query: wanted.query, Header: http.Header{}, Body: wanted.body}
	if !strings.HasPrefix(wanted.operation, "get") && !strings.HasPrefix(wanted.operation, "list") {
		key := wanted.key
		if key == "" {
			key = string(wire.NewID())
		}
		input.Header.Set("Idempotency-Key", key)
	}
	if wanted.based != 0 {
		input.Header.Set("If-Match", strconv.Quote(strconv.Itoa(wanted.based)))
	}
	_, err := s.client(wanted.by).Call(ctx, wanted.operation, input, into)
	if err == nil {
		return ""
	}
	if received, answered := client.Received(err); answered {
		return strings.TrimPrefix(received.Code, "k08.")
	}
	return err.Error()
}

// client returns the client of K01 with the session of a person.
func (s *stage) client(by wire.Pseudonym) *client.Client {
	s.t.Helper()
	if s.clients[string(by)] == nil {
		session := s.Issuer.Session(callctx.Token{Subject: by, Area: areas[by]})
		s.clients[string(by)] = s.Client("k01", s.provider(), session)
	}
	return s.clients[string(by)]
}

// must sends a request that has to succeed.
func (s *stage) must(wanted request, into any) {
	s.t.Helper()
	if code := s.do(wanted, into); code != "" {
		s.t.Fatalf("%s: %s", wanted.operation, code)
	}
}

// wait returns as soon as a condition holds.
func (s *stage) wait(what string, holds func() bool) {
	s.t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("not seen in time: %s\n%s", what, strings.Join(s.unit.Log.Messages(), "\n"))
		}
	}
}

// begun returns a new draft of the owner, for a new agent or as the members say.
func (s *stage) begun(wanted members) drafts.Shown {
	s.t.Helper()
	if wanted == nil {
		wanted = members{"agent": newAgent(nil)}
	}
	var made drafts.Shown
	s.must(request{by: owner, operation: "createDraft", body: wanted}, &made)
	return made
}

// newAgent returns what K04 has to know about a new agent, with some members changed.
func newAgent(changes members) members {
	made := members{
		"name": "Orders", "responsible": deputy, "purpose": "answer-question", "risk_class": "limited",
	}
	maps.Copy(made, changes)
	return made
}

// ofOrders returns the manifest of a tool that looks up orders, with this description.
func ofOrders(description string) members {
	return members{
		"description": description, "protocol": "rest", "endpoint": "https://crm.example.org", "tool_class": "A",
		"reads": []members{{
			"name": "search", "description": "Finds the orders of a customer", "parameters": members{
				"type": "object", "additionalProperties": false,
				"properties": members{"id": members{"type": "integer"}},
			},
		}},
	}
}

// ofAgent returns the definition of an agent, with some members changed.
func ofAgent(changes members) members {
	made := members{
		"description": "Answers questions about orders", "instructions": "Answer from the sources only.",
		"models": []string{"large-3"}, "data_classes": []string{"internal"}, "autonomy": "assist",
		"rule_of_two": []string{"sensitive_data"},
	}
	maps.Copy(made, changes)
	return made
}
