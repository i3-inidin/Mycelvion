// The stage of the tests: the running unit with a real database. K02, K03, K04, K13 and K14 are stand-ins;
// K03 decides by the rules that every installation starts with (contracts/k03-policies).

package main

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/api"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
)

const (
	patience = 20 * time.Second
	// configuration is the one of the installation that the tests run in.
	configuration = "../tests/configuration.json"
)

// The people of the tests. The owner and the deputy answer for the agent and the tool.
const (
	owner     wire.Pseudonym = "p-aaaaaaaaaaaaaaaaaaaaaaaaaa"
	deputy    wire.Pseudonym = "p-bbbbbbbbbbbbbbbbbbbbbbbbbb"
	admin     wire.Pseudonym = "p-cccccccccccccccccccccccccc"
	auditor   wire.Pseudonym = "p-dddddddddddddddddddddddddd"
	colleague wire.Pseudonym = "p-eeeeeeeeeeeeeeeeeeeeeeeeee"
	outsider  wire.Pseudonym = "p-ffffffffffffffffffffffffff"
)

// areaOf says in which area somebody works.
func areaOf(person wire.Pseudonym) wire.Area {
	if person == outsider {
		return "trade"
	}
	return "works"
}

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is a running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t        *testing.T
	unit     *trusttest.Unit
	address  string
	settings map[string]string
	database *store.Store
	register *register
	brakes   *brakes

	mu      sync.Mutex
	clients map[string]*client.Client
}

// start runs the unit without an event transport and without K17.
func start(t *testing.T) *stage {
	t.Helper()
	kernel := trusttest.New(t)
	return begin(t, kernel, storetest.Settings(t, kernel.Installation))
}

// begin runs the unit with a database and further settings.
func begin(t *testing.T, kernel *trusttest.Kernel, settings map[string]string) *stage {
	t.Helper()
	kernel.Rules.Allow(decide)
	register, all := startRegister(t, kernel)
	brakes, address := startBrakes(t, kernel)
	all["EVENTS_ADDRESS"], all["K17_ADDRESS"] = "127.0.0.1:1", "https://127.0.0.1:1"
	all["CONFIGURATION_FILE"] = configuration
	maps.Copy(all, address)
	maps.Copy(all, settings)
	made := &stage{
		Kernel: kernel, t: t, settings: all, register: register, brakes: brakes, clients: map[string]*client.Client{},
	}
	made.unit = kernel.Start(component(), all)
	made.address = made.unit.Address()
	return made
}

// written returns the path of a file with a configuration.
func written(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "configuration.json")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// decide says what K03 allows: those who answer for an agent or a tool handle its incidents, operations
// handles all of its area and the rules, and auditors read.
func decide(asked trusttest.Asked) bool {
	incident, reads := asked.Resource.Type == "Incident", asked.Action == string(desk.Read)
	area := string(areaOf(asked.Subject))
	if asked.Acting != "" || incident && fmt.Sprint(asked.Resource.Attributes["area"]) != area {
		return false
	}
	owners, _ := asked.Resource.Attributes["owners"].([]any)
	return asked.Subject == admin || reads && asked.Subject == auditor ||
		incident && slices.Contains(owners, any(string(asked.Subject)))
}

// request is a call of the unit: by a person through K01, or by a component on its own account.
type request struct {
	by        wire.Pseudonym
	component string
	operation string
	incident  wire.ID
	query     url.Values
	// key is the Idempotency-Key; every request that changes something has one of its own otherwise.
	key  string
	body any
}

// do sends a request, reads the answer into a value and returns the code of an error, without the
// component.
func (s *stage) do(wanted request, into any) string {
	s.t.Helper()
	call, caller := callctx.NewCall("operations"), "k01"
	if wanted.by == "" {
		call.Purpose, caller = "system.incidents", wanted.component
	} else {
		call.Token = &callctx.Token{Subject: wanted.by, Area: areaOf(wanted.by)}
	}
	ctx, cancel := callctx.With(s.t.Context(), call)
	defer cancel()
	input := client.Input{
		Path: map[string]string{"incident": string(wanted.incident)}, Query: wanted.query, Body: wanted.body,
	}
	if wanted.body != nil || wanted.key != "" {
		key := wanted.key
		if key == "" {
			key = string(wire.NewID())
		}
		input.Header = http.Header{"Idempotency-Key": {key}}
	}
	_, err := s.client(caller, wanted.by).Call(ctx, wanted.operation, input, into)
	if err == nil {
		return ""
	}
	if received, answered := client.Received(err); answered {
		return strings.TrimPrefix(received.Code, "k21.")
	}
	return err.Error()
}

// client returns the client of a component, with the session of a person if there is one.
func (s *stage) client(caller string, by wire.Pseudonym) *client.Client {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	name := caller + " " + string(by)
	if s.clients[name] == nil {
		var session client.Tokens
		if by != "" {
			session = s.Issuer.Session(callctx.Token{Subject: by, Area: areaOf(by)})
		}
		s.clients[name] = s.Client(caller, client.Provider{
			Workload: "k21", Address: s.address, Contract: api.Incidents,
		}, session)
	}
	return s.clients[name]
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
			s.t.Fatalf("not seen in time: %s\n%s", what, s.said())
		}
	}
}

// said returns what the unit has logged, and why the first event was not handled.
func (s *stage) said() string {
	s.t.Helper()
	const unhandled = "event not handled"
	messages := s.unit.Log.Messages()
	if slices.Contains(messages, unhandled) {
		messages = append(messages, "first: "+s.unit.Log.Attribute(s.t, unhandled, "error"))
	}
	return strings.Join(messages, "\n")
}

// own returns the database of the unit.
func (s *stage) own() *store.Store {
	s.t.Helper()
	if s.database == nil {
		steps, err := postgres.Migrations()
		if err != nil {
			s.t.Fatal(err)
		}
		s.database, err = storetest.OpenWith(s.t, s.Installation, s.settings, steps, privacy.Tables())
		if err != nil {
			s.t.Fatal(err)
		}
	}
	return s.database
}

// count returns a number from the database of the unit.
func (s *stage) count(query string, arguments ...any) (found int64) {
	s.t.Helper()
	err := s.own().Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), query, arguments...).Scan(&found)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

// change changes the database of the unit, for what would otherwise take days.
func (s *stage) change(statement string) {
	s.t.Helper()
	err := s.own().Write(s.t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(s.t.Context(), statement)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

// fields returns the fields of an entry of the evidence chain.
func fields(t *testing.T, proof trusttest.Entry) map[string]any {
	t.Helper()
	var found map[string]any
	if err := json.Unmarshal(proof.Fields, &found); err != nil {
		t.Fatal(err)
	}
	return found
}
