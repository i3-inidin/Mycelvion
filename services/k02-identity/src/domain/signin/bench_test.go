// The bench of the tests: a provider whose IDM, directory, database and evidence chain say what the test
// wants.

package signin_test

import (
	"context"
	"encoding/json/v2"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

const (
	address  = "https://k02.test"
	home     = "https://k01.example.org/signed-in"
	browser  = "the browser that began"
	person   = "p-01h2xcejqtf2nbrexx3vqjhp41"
	loginURL = "https://idm.example.org/authorize"
)

// bench plays everything a provider works with, for one person at one IDM.
type bench struct {
	*signin.Provider

	t *testing.T
	// said is what the IDM says about the person, asked what it was asked for last.
	said  signin.Statement
	asked signin.Attempt
	// known is the person in the directory.
	known *directory.Person
	// unnamed says that the key of the names is halted.
	unnamed bool
	// The errors of the parts around the provider.
	noWay, noAnswer, noEntry, noRow, noPerson error

	tickets  map[string][]byte
	outcomes []signin.Outcome
	runs     map[wire.ID]bool
}

// newBench returns a bench on which one person can sign in over the client k01-web.
func newBench(t *testing.T) *bench {
	t.Helper()
	made := &bench{
		t: t, said: signin.Statement{SignedIn: time.Now(), Class: "1", Methods: []string{"pwd"},
			Assertion: wire.SHA256([]byte("said by the IDM"))},
		known:   &directory.Person{Pseudonym: person, State: directory.Active},
		tickets: map[string][]byte{}, runs: map[wire.ID]bool{},
	}
	clients, err := signin.NewClients(signin.Client{
		Name: "k01-web", Redirects: []string{home, home + "?again=1"},
		Scope: tokens.NewScope("read:knowledge", "read:model"),
	})
	if err != nil {
		t.Fatal(err)
	}
	made.Provider = signin.NewProvider(signin.Settings{
		Address: address, Clients: clients, Connections: []signin.IDM{idm{made}},
		Directory: made, Tickets: made, Records: made,
	})
	return made
}

// idm is the IDM of a bench.
type idm struct{ *bench }

// ID implements signin.IDM.
func (idm) ID() string { return "staff" }

// Begin implements signin.IDM.
func (i idm) Begin(attempt signin.Attempt) (string, error) {
	i.asked = attempt
	return loginURL, i.noWay
}

// Complete implements signin.IDM.
func (i idm) Complete(_ context.Context, attempt signin.Attempt, _ signin.Answer) (*signin.Statement, error) {
	if attempt != i.asked {
		i.t.Errorf("began %+v and ended %+v", i.asked, attempt)
	}
	said := i.said
	return &said, i.noAnswer
}

// SignIn implements signin.Directory.
func (b *bench) SignIn(ctx context.Context, _ directory.Observation) (*directory.Person, bool, error) {
	b.note(ctx)
	return b.known, b.unnamed, b.noPerson
}

// Put implements signin.Tickets.
func (b *bench) Put(ctx context.Context, ticket signin.Ticket) error {
	b.note(ctx)
	text, err := json.Marshal(ticket.Content)
	if err != nil {
		b.t.Error(err)
	}
	if ticket.Life <= 0 || ticket.Life > signin.AttemptLife {
		b.t.Errorf("a ticket of kind %s is good for %s", ticket.Kind, ticket.Life)
	}
	if b.noRow == nil {
		b.tickets[string(ticket.Kind)+" "+ticket.Value] = text
	}
	return b.noRow
}

// Take implements signin.Tickets.
func (b *bench) Take(_ context.Context, kind signin.Kind, value string, content any) (bool, error) {
	text, found := b.tickets[string(kind)+" "+value]
	if !found {
		return false, nil
	}
	delete(b.tickets, string(kind)+" "+value)
	return true, json.Unmarshal(text, content)
}

// SignedIn implements signin.Records.
func (b *bench) SignedIn(ctx context.Context, outcome signin.Outcome) (wire.EvidenceRef, error) {
	b.note(ctx)
	if b.noEntry != nil {
		return wire.EvidenceRef{}, b.noEntry
	}
	b.outcomes = append(b.outcomes, outcome)
	return wire.EvidenceRef{Sequence: uint64(len(b.outcomes)), Hash: wire.SHA256(nil)}, nil
}

// note remembers to which run a piece of work belongs.
func (b *bench) note(ctx context.Context) {
	call, inRun := callctx.From(ctx)
	if !inRun {
		b.t.Error("a piece of work belongs to no run")
	}
	b.runs[call.Run] = true
}

// request returns what a client asks for.
func request() signin.Request {
	return signin.Request{
		Client: "s-k01-web", Redirect: home, State: "state of k01", Nonce: "nonce of k01",
		Challenge: strings.Repeat("c", 43), Key: strings.Repeat("k", 43),
	}
}

// inRun returns the context of a call that has a run of its own.
func (b *bench) inRun(purpose string) context.Context {
	b.t.Helper()
	ctx, cancel := callctx.With(b.t.Context(), callctx.NewCall(purpose))
	b.t.Cleanup(cancel)
	return ctx
}

// begin takes a request to the IDM and returns the state that comes back from there.
func (b *bench) begin(wanted signin.Request) string {
	b.t.Helper()
	uri, err := b.Push(b.inRun("chat.answer"), "k01-web", wanted)
	if err != nil {
		b.t.Fatal(err)
	}
	step, err := b.Begin(b.inRun("system.anonymous"), wanted.Client, uri, browser)
	if err != nil || step.Address != loginURL || step.Failure != nil {
		b.t.Fatalf("on the way to the IDM: %+v, %v", step, err)
	}
	return b.asked.State
}

// finish takes a browser from the IDM to the client.
func (b *bench) finish(state string) (*signin.Step, error) {
	b.t.Helper()
	return b.Finish(b.inRun("system.anonymous"), signin.Return{
		Connection: "staff", State: state, Browser: browser, Answer: signin.Answer{Code: "code of the IDM"},
	})
}

// answer returns what the client reads in the address the browser goes to.
func (b *bench) answer(step *signin.Step) url.Values {
	b.t.Helper()
	reached, err := url.Parse(step.Address)
	if err != nil {
		b.t.Fatal(err)
	}
	query := reached.Query()
	if !strings.HasPrefix(step.Address, home+"?") || query.Get("iss") != address ||
		query.Get("state") != "state of k01" {
		b.t.Errorf("the browser goes to %s", step.Address)
	}
	return query
}
