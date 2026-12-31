// Package privacytest plays K17 for the tests of a component that keeps data of people, and has the
// cases that every such component passes (K17 LLD 3.2). The stand-in serves the real contract, publishes
// real events and takes only what the real K17 would take. Nothing here runs outside of tests.
package privacytest

import (
	"crypto/rand"
	_ "embed"
	"encoding/json/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	workload = "k17"
	// patience bounds how long a component may take for a request, with one failure in between.
	patience = 30 * time.Second
)

//go:embed generated/k17.errors.v1.json
var errorsText []byte

// Publisher is K17 among the units of an event transport (eventstest.Start).
var Publisher = transport.Unit{Workload: workload, Publishes: privacy.Events}

// K17 is the stand-in for one component.
type K17 struct {
	// Address is where it serves k17.privacy.v1.
	Address string

	component string
	stream    jetstream.JetStream
	catalogue *problem.Catalogue

	mu       sync.Mutex
	requests map[wire.ID]*request
	holds    map[wire.Pseudonym]wire.ID
	asked    map[wire.Pseudonym]int
	// checked counts how often the component has asked whether it may act on a request.
	checked map[wire.ID]int
	silent  bool
}

// request is a request with everything the component has confirmed.
type request struct {
	task
	said []Confirmation
	// again are the confirmations that the component has carried out an erasure once more after a restore.
	again []Confirmation
	// rejected says that the controller has refused the request.
	rejected bool
}

// task is the content of the events that ask a component to act.
type task struct {
	Request  wire.ID          `json:"request"`
	Kind     privacy.Kind     `json:"kind"`
	Subject  wire.Pseudonym   `json:"subject"`
	Holders  []string         `json:"holders"`
	Due      wire.Timestamp   `json:"due"`
	Round    int              `json:"round"`
	Evidence wire.EvidenceRef `json:"evidence"`
}

// Start plays K17 until the test ends. The transport carries Publisher and the component, which follows
// privacy.Subject. The workload is that of the component.
func Start(
	t *testing.T, installation *servicetest.Installation, carrier *eventstest.Transport, component string,
) *K17 {
	t.Helper()
	number, _, _ := strings.Cut(component, "-")
	made := &K17{
		component: number, stream: carrier.Connect(t, workload), catalogue: problem.MustLoad(workload, errorsText),
		requests: map[wire.ID]*request{}, holds: map[wire.Pseudonym]wire.ID{}, asked: map[wire.Pseudonym]int{},
		checked: map[wire.ID]int{},
	}
	made.Address = installation.Serve(workload, server.Settings{
		Catalogue: made.catalogue, Verifier: &callctx.Verifier{},
		Provided: []server.Provided{{Contract: privacy.Contract, Handlers: server.Handlers{
			"confirm": made.confirm, "checkLegalHolds": made.check, "listErasures": made.list,
			"checkRequest": made.still,
		}}},
	})
	return made
}

// Settings are those with which a component finds the stand-in.
func (k *K17) Settings() map[string]string { return map[string]string{"K17_ADDRESS": k.Address} }

// Somebody returns the pseudonym of a person whom nobody knows yet.
func Somebody() wire.Pseudonym {
	return wire.Pseudonym("p-" + strings.ToLower(rand.Text()))
}

// Open sends the component a request of a person.
func (k *K17) Open(t *testing.T, kind privacy.Kind, person wire.Pseudonym) wire.ID {
	t.Helper()
	made := k.task(kind, person)
	k.mu.Lock()
	k.requests[made.Request] = &request{task: made}
	k.mu.Unlock()
	k.ask(t, made)
	return made.Request
}

// OpenUnknown sends the component a request that K17 does not know any more, e.g. because its own database is older
// than the event.
func (k *K17) OpenUnknown(t *testing.T, kind privacy.Kind, person wire.Pseudonym) {
	t.Helper()
	k.ask(t, k.task(kind, person))
}

// task returns what a new request asks of the component.
func (k *K17) task(kind privacy.Kind, person wire.Pseudonym) task {
	return task{
		Request: wire.NewID(), Kind: kind, Subject: person, Holders: []string{k.component},
		Due: wire.At(time.Now().AddDate(0, 1, 0)), Round: 1, Evidence: reference(),
	}
}

// Repeat sends a request again, as K17 does when it misses the confirmation.
func (k *K17) Repeat(t *testing.T, request wire.ID) {
	t.Helper()
	k.ask(t, k.get(t, request).task)
}

// Hold lets a legal hold keep what the component has about a person.
func (k *K17) Hold(person wire.Pseudonym) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.holds[person] = wire.NewID()
}

// Release ends the hold, and the component can go on with what it has refused.
func (k *K17) Release(t *testing.T, person wire.Pseudonym) {
	t.Helper()
	k.mu.Lock()
	delete(k.holds, person)
	var waiting []wire.ID
	for id, each := range k.requests {
		held := len(each.said) > 0 && each.said[len(each.said)-1].Result == refused
		if each.Subject == person && !each.rejected && held {
			waiting = append(waiting, id)
		}
	}
	k.mu.Unlock()
	for _, each := range waiting {
		k.Resume(t, each)
	}
}

// Resume asks for an erasure in a new round, as K17 does when K02 has erased the person after the
// component has confirmed.
func (k *K17) Resume(t *testing.T, request wire.ID) {
	t.Helper()
	k.mu.Lock()
	k.requests[request].Round++
	k.mu.Unlock()
	k.ask(t, k.get(t, request).task)
}

// ask publishes the event that asks the component to act.
func (k *K17) ask(t *testing.T, asked task) {
	t.Helper()
	kind := "k17.request.opened"
	if asked.Round > 1 {
		kind = "k17.request.resumed"
	}
	k.publish(t, kind, asked)
}

// Complete says that all components have confirmed a request.
func (k *K17) Complete(t *testing.T, request wire.ID) { k.end(t, "k17.request.completed", request) }

// Reject says that the controller refuses a request.
func (k *K17) Reject(t *testing.T, request wire.ID) {
	t.Helper()
	k.RejectUnheard(request)
	k.end(t, "k17.request.rejected", request)
}

// RejectUnheard refuses a request without an event: the component had it before its database was put back, and it
// does not come again.
func (k *K17) RejectUnheard(request wire.ID) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.requests[request].rejected = true
}

// end publishes the end of a request.
func (k *K17) end(t *testing.T, kind string, request wire.ID) {
	t.Helper()
	found := k.get(t, request)
	k.publish(t, kind, map[string]any{
		"request": request, "kind": found.Kind, "subject": found.Subject, "evidence": found.Evidence,
	})
}

// Fail lets every call to K17 fail until it is ended.
func (k *K17) Fail(fails bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.silent = fails
}

// Asked returns how often the component has asked for legal holds of a person.
func (k *K17) Asked(person wire.Pseudonym) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.asked[person]
}

// Checked returns how often the component has asked whether it may act on a request.
func (k *K17) Checked(request wire.ID) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.checked[request]
}

// Confirmed waits until the component has confirmed a request so many times, and returns the last
// confirmation.
func (k *K17) Confirmed(t *testing.T, request wire.ID, times int) Confirmation {
	t.Helper()
	for end := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
		said := k.get(t, request).said
		if len(said) >= times {
			return said[len(said)-1]
		}
		if time.Now().After(end) {
			t.Fatalf("the component has confirmed the request %d times instead of %d", len(said), times)
		}
	}
}

// Repeated waits until the component says how it has carried out an erasure again, and returns what it says.
func (k *K17) Repeated(t *testing.T, request wire.ID) Confirmation {
	t.Helper()
	for end := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
		if said := k.Repetitions(t, request); len(said) > 0 {
			return said[len(said)-1]
		}
		if time.Now().After(end) {
			t.Fatal("K17 does not learn that the component has carried out the erasure again")
		}
	}
}

// Repetitions returns what the component has said so far about carrying out an erasure again.
func (k *K17) Repetitions(t *testing.T, request wire.ID) []Confirmation {
	t.Helper()
	return k.get(t, request).again
}

// get returns the state of a request.
func (k *K17) get(t *testing.T, id wire.ID) request {
	t.Helper()
	k.mu.Lock()
	defer k.mu.Unlock()
	found, known := k.requests[id]
	if !known {
		t.Fatalf("there is no request %s", id)
	}
	return request{found.task, slices.Clone(found.said), slices.Clone(found.again), found.rejected}
}

// publish sends an event as K17 does.
func (k *K17) publish(t *testing.T, kind string, content any) {
	t.Helper()
	event, err := events.New(privacy.Events, "test/"+workload, wire.NewID(), kind, content)
	if err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.stream.Publish(t.Context(), privacy.Subject, text); err != nil {
		t.Fatal(err)
	}
}
