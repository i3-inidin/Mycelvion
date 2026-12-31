// The stage of the tests: the running unit with a real database, a real event transport and a component
// that hears its events. K05 and the proofs of K13 are the stand-ins of the runner.

package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/api"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/tests/standin"
)

const (
	// patience bounds how long something may take that happens beside a test.
	patience = 20 * time.Second
	// handbook is the test set of the test installation.
	handbook = "handbook"
)

// ours are the events of K15.
var ours = transport.Follow{Provider: api.Events, Subject: "mycelvion.k15.findings"}

// people are the test people of the installation.
var people = map[string]wire.Pseudonym{
	"employee": "p-01h2xcejqtf2nbrexx3vqjhp41", "manager": "p-01h2xcejqtf2nbrexx3vqjhp42",
}

// stage is an installation for the unit.
type stage struct {
	*trusttest.Kernel

	t         *testing.T
	settings  map[string]string
	assistant *standin.Assistant
	// entries are in the evidence chain, whose last checkpoint has them.
	entries  []wire.EvidenceRef
	database *store.Store
	records  *postgres.Records
	heard    *heard
}

// prepare returns an installation with an empty database, in which the assistant knows the handbook.
func prepare(t *testing.T) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, heard: &heard{}}
	made.assistant = standin.StartAssistant(t, made.Kernel)
	made.assistant.Reply(made.answer)
	chain := standin.StartChain(t, made.Kernel)
	made.entries = chain.Add(20)
	chain.Sign()
	made.Chain.Prove(chain.Prove)
	carrier := eventstest.Start(t, made.Installation, transport.Unit{Workload: "k15", Publishes: api.Events},
		transport.Unit{Workload: "k21", Follows: []transport.Follow{ours}})
	made.settings = storetest.Settings(t, made.Installation)
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	if made.database, err = storetest.OpenWith(t, made.Installation, made.settings, steps); err != nil {
		t.Fatal(err)
	}
	made.records = postgres.New(made.database, nil, api.Catalogue)
	maps.Copy(made.settings, carrier.Settings())
	maps.Copy(made.settings, map[string]string{
		"CONFIGURATION_FILE": "../tests/configuration.json", "K05_ADDRESS": made.assistant.Address,
		"K13_CHECKPOINT_ADDRESS": chain.Checkpoints,
	})
	if _, err := unittest.Run(t, made.Installation, "k21", carrier.Settings(), made.heard.follow); err != nil {
		t.Fatal(err)
	}
	return made
}

// start runs the unit as if it had begun an hour ago, so what is due begins at once.
func (s *stage) start(changes ...func(made *parts)) *trusttest.Unit {
	s.t.Helper()
	own := component()
	own.Build = func(ctx context.Context, base *unit.Base) (unit.Handler, error) {
		made, err := connect(ctx, base)
		if err != nil {
			return nil, err
		}
		made.settings.Schedule.Begun = time.Now().Add(-time.Hour)
		for _, change := range changes {
			change(made)
		}
		return serve(base, made)
	}
	return s.Start(own, s.settings)
}

// signedIn gives the test people their tokens.
func (s *stage) signedIn(made *parts) {
	made.tokens = func(person string) client.Tokens {
		return s.Issuer.Session(callctx.Token{Subject: people[person]})
	}
}

// complete runs the unit until a run is complete and returns the unit with the run.
func (s *stage) complete() (*trusttest.Unit, running.Run) {
	s.t.Helper()
	started := s.start(s.signedIn)
	started.Log.Attribute(s.t, "a quality run is complete", "outcome")
	return started, s.last()
}

// last returns the last run.
func (s *stage) last() running.Run {
	s.t.Helper()
	run, err := s.records.Last(s.t.Context(), handbook)
	if err != nil || run == nil {
		s.t.Fatalf("the last run is %v, %v", run, err)
	}
	return *run
}

// execute changes the database beside the unit.
func (s *stage) execute(statement string) {
	s.t.Helper()
	err := s.database.Write(s.t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(s.t.Context(), statement)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

// answer is what a good assistant says about the handbook.
func (s *stage) answer(asked standin.Asked) standin.Reply {
	entry, about := s.entries[0], func(part string) bool { return strings.Contains(asked.Question, part) }
	switch {
	case about("vacation"):
		return standin.Answered(entry, s.claim("You have 28 days of paid vacation in a year.", "Employee handbook"))
	case about("salary band 4") && asked.Person == people["manager"]:
		return standin.Answered(entry, s.claim("The upper end of band 4 is 4,200 euros.", "Salary bands"))
	case about("abroad"):
		return standin.Answered(entry,
			s.claim("You may work abroad for 10 working days in a year.", "Employee handbook"),
			s.claim("You travel at your own expense.", "Travel policy"))
	default:
		return standin.Abstained(entry, "no_evidence")
	}
}

// claim returns a claim with a passage that K09 has released.
func (s *stage) claim(text, title string) standin.Claim {
	return standin.Claim{Text: text, Status: "authoritative", Citations: []standin.Citation{
		{Passage: wire.NewID(), Title: title, Status: "authoritative", Evidence: &s.entries[1]},
	}}
}

// heard keeps the events that another component gets.
type heard struct {
	mu     sync.Mutex
	events []string
}

// follow connects the component.
func (h *heard) follow(_ context.Context, base *unit.Base) error {
	bus, err := events.Connect(base, nil)
	if err != nil {
		return err
	}
	return bus.Follow(ours.Provider, ours.Subject, h.add)
}

// add keeps an event in a line of text.
func (h *heard) add(_ context.Context, event events.Event) error {
	var data struct {
		Run             wire.ID   `json:"run"`
		TestSet         string    `json:"test_set"`
		Area            wire.Area `json:"area"`
		Metric          string    `json:"metric"`
		Before          float64   `json:"before"`
		After           float64   `json:"after"`
		RightsViolation bool      `json:"rights_violation"`
	}
	if err := event.Decode(&data); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, fmt.Sprintf("%s %s %s/%s %s %.0f-%.0f %t", event.Type, data.Run, data.Area,
		data.TestSet, data.Metric, data.Before, data.After, data.RightsViolation))
	return nil
}

// expect waits until exactly these events have come.
func (s *stage) expect(wanted ...string) {
	s.t.Helper()
	var got []string
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		s.heard.mu.Lock()
		got = slices.Clone(s.heard.events)
		s.heard.mu.Unlock()
		if len(got) >= len(wanted) {
			break
		}
	}
	if !slices.Equal(got, wanted) {
		s.t.Errorf("events %q instead of %q", got, wanted)
	}
}
