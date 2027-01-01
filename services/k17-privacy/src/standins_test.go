// Stand-ins of the stage: what K02 knows about people, K09 that erases objects, and a consumer of K17's
// events.

package main

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/api"
)

// known is what K02 knows about somebody.
type known struct {
	state string
	areas []wire.Area
}

// directory answers questions about people as K02 does.
type directory struct {
	address   string
	catalogue *problem.Catalogue

	mu      sync.Mutex
	people  map[wire.Pseudonym]known
	failure string
}

// startDirectory starts a directory with the people of the tests.
func startDirectory(t *testing.T, kernel *trusttest.Kernel) *directory {
	t.Helper()
	made := &directory{catalogue: servicetest.Catalogue(t, "k02"), people: map[wire.Pseudonym]known{}}
	for _, person := range []wire.Pseudonym{mia, mats, lena, lars, dora} {
		made.people[person] = known{"active", []wire.Area{"default"}}
	}
	made.people[olga] = known{"active", []wire.Area{other}}
	made.address = kernel.Serve("k02", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k02"),
		Provided: []server.Provided{{
			Contract: tokens.Contract, Handlers: server.Handlers{"getFacts": made.getFacts},
		}},
	})
	return made
}

// getFacts answers the operation of the same name.
func (d *directory) getFacts(_ context.Context, request *server.Request) (*server.Answer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failure != "" {
		return nil, d.catalogue.New(d.failure)
	}
	person := wire.Pseudonym(request.Path["principal"])
	found, exists := d.people[person]
	if !exists {
		return nil, d.catalogue.New("invalid.not_found")
	}
	return server.JSON(http.StatusOK, map[string]any{
		"principal": person, "kind": "person", "state": found.state, "areas": found.areas, "groups": []string{},
		"as_of": wire.Now(),
	}), nil
}

// know changes what the directory knows about a person.
func (d *directory) know(person wire.Pseudonym, state string, areas ...wire.Area) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.people[person] = known{state, areas}
}

// fail lets every question fail with a reason; an empty one ends that.
func (d *directory) fail(reason string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failure = reason
}

// knowledge erases objects as K09 does, and says before whose they are.
type knowledge struct {
	catalogue *problem.Catalogue

	mu     sync.Mutex
	owners map[wire.ID]wire.Pseudonym
	erased []string
	// decisions are the entries that the orders name.
	decisions []wire.EvidenceRef
	// failure is that of all operations, broken only that of an erasure.
	failure, broken string
}

// newKnowledge returns a K09 that has every object. It answers together with its export (startShelves).
func newKnowledge(t *testing.T) *knowledge {
	t.Helper()
	return &knowledge{catalogue: servicetest.Catalogue(t, "k09"), owners: map[wire.ID]wire.Pseudonym{}}
}

// handlers are the operations that K17 calls for a decision.
func (k *knowledge) handlers() server.Handlers {
	return server.Handlers{"erase": k.erase, "listAffected": k.listAffected}
}

// listAffected answers the operation of the same name. Only owners are concerned.
func (k *knowledge) listAffected(_ context.Context, request *server.Request) (*server.Answer, error) {
	var asked struct {
		Objects []wire.ID `json:"objects"`
	}
	if err := request.Decode(&asked); err != nil {
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.failure != "" {
		return nil, k.catalogue.New(k.failure)
	}
	affected := []map[string]any{}
	for _, each := range asked.Objects {
		persons := []wire.Pseudonym{}
		if owner := k.owners[each]; owner != "" {
			persons = append(persons, owner)
		}
		affected = append(affected, map[string]any{"object": each, "persons": persons})
	}
	return server.JSON(http.StatusOK, map[string]any{"affected": affected, "gone": []wire.ID{}}), nil
}

// erase answers the operation of the same name and remembers who has had what erased.
func (k *knowledge) erase(_ context.Context, request *server.Request) (*server.Answer, error) {
	var order struct {
		Request  wire.ID          `json:"request"`
		Decision wire.EvidenceRef `json:"decision"`
		Objects  []wire.ID        `json:"objects"`
	}
	if err := request.Decode(&order); err != nil {
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if failure := cmp.Or(k.failure, k.broken); failure != "" {
		return nil, k.catalogue.New(failure)
	}
	k.decisions = append(k.decisions, order.Decision)
	done := []map[string]any{}
	for _, each := range order.Objects {
		k.erased = append(k.erased, fmt.Sprintf("%s %s %s", request.Call.Token.Subject, order.Request, each))
		done = append(done, map[string]any{
			"object": each, "sequence": len(k.erased),
			"evidence": wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte(each))},
		})
	}
	return server.JSON(http.StatusAccepted, map[string]any{"erased": done, "unknown": []wire.ID{}}), nil
}

// fail lets everything fail with a reason; an empty one ends that.
func (k *knowledge) fail(reason string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.failure = reason
}

// spoil lets only erasures fail with a reason; an empty one ends that.
func (k *knowledge) spoil(reason string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.broken = reason
}

// belongs gives an object an owner.
func (k *knowledge) belongs(object wire.ID, owner wire.Pseudonym) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.owners[object] = owner
}

// named returns the entries about the decisions that the orders named.
func (k *knowledge) named() []wire.EvidenceRef {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.decisions)
}

// orders returns what was erased, as "<person> <request> <object>".
func (k *knowledge) orders() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.erased)
}

// followed are the events that the consumer follows.
var followed = []transport.Follow{
	{Provider: api.Events, Subject: "mycelvion.k17.requests"},
	{Provider: api.Events, Subject: "mycelvion.k17.legal-holds"},
	{Provider: api.Events, Subject: "mycelvion.k17.configuration"},
}

// heard keeps the events that the consumer got.
type heard struct {
	mu     sync.Mutex
	events []string
}

// follow connects the consumer.
func (h *heard) follow(_ context.Context, base *unit.Base) error {
	bus, err := events.Connect(base, nil)
	if err != nil {
		return err
	}
	for _, each := range followed {
		if err := bus.Follow(each.Provider, each.Subject, h.add); err != nil {
			return err
		}
	}
	return nil
}

// add keeps an event as its type and its data, in the order of the names. An entry of the evidence chain
// has to be there where the contract wants one, but no test knows its number.
func (h *heard) add(_ context.Context, event events.Event) error {
	var data map[string]any
	if err := event.Decode(&data); err != nil {
		return err
	}
	delete(data, "evidence")
	text, err := json.Marshal(data, json.Deterministic(true))
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, fmt.Sprintf("%s %s", event.Type, text))
	return nil
}

// expect waits until exactly these events have come. The transport keeps their order only within a subject,
// so each subject is compared by itself.
func (s *stage) expect(wanted ...string) {
	s.t.Helper()
	bySubject := func(one, other string) int {
		return strings.Compare(strings.Split(one, ".")[1], strings.Split(other, ".")[1])
	}
	slices.SortStableFunc(wanted, bySubject)
	var got []string
	s.wait(fmt.Sprintf("the events %q", wanted), func() bool {
		s.heard.mu.Lock()
		defer s.heard.mu.Unlock()
		got = slices.Clone(s.heard.events)
		return len(got) >= len(wanted)
	})
	slices.SortStableFunc(got, bySubject)
	if !slices.Equal(got, wanted) {
		s.t.Errorf("events %q instead of %q", got, wanted)
	}
}
