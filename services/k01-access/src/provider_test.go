// The components that answer people through K01, played by the tests.

package main

import (
	"context"
	"encoding/json/jsontext"
	"maps"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-contract/sample"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// provider plays another component. An operation that no test has set up is not built.
type provider struct {
	t         *testing.T
	address   string
	contract  *contract.Contract
	catalogue *problem.Catalogue

	mu       sync.Mutex
	handlers server.Handlers
	requests []*server.Request
}

// play runs a provider with the certificate of its unit. It lets in every caller from outside, so that the
// test sees what they bring.
func play(t *testing.T, kernel *trusttest.Kernel, unit string, provided *contract.Contract) *provider {
	t.Helper()
	played := &provider{
		t: t, contract: provided, catalogue: problem.Shared(provided.Component()), handlers: server.Handlers{},
	}
	all := server.Handlers{}
	for _, operation := range provided.Operations() {
		all[operation.ID] = played.answer
	}
	if unit == "k14" {
		maps.Copy(all, kernel.Halts.Handlers()) // every component follows them there
	}
	everybody := func(*http.Request) (callctx.Call, error) { return callctx.NewCall("system.anonymous"), nil }
	played.address = kernel.Serve(unit, server.Settings{
		Catalogue: played.catalogue, Verifier: kernel.Issuer.Verifier(unit),
		Provided: []server.Provided{{Contract: provided, Handlers: all, Outside: everybody}},
	})
	return played
}

// compared is what the unit asks K17 by itself, whatever a test is about: which erasures its database lacks.
const compared = "listErasures"

// answer answers every operation as the test has said.
func (p *provider) answer(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if request.Operation.ID == compared {
		return server.JSON(http.StatusOK, map[string]any{"erasures": []any{}}), nil
	}
	p.mu.Lock()
	p.requests = append(p.requests, request)
	handler := p.handlers[request.Operation.ID]
	p.mu.Unlock()
	if handler == nil {
		return nil, p.catalogue.New("unavailable.not_built")
	}
	return handler(ctx, request)
}

// on says how an operation is answered from now on.
func (p *provider) on(operation string, handler server.Handler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.handlers[operation] = handler
}

// last returns the newest request that has come in.
func (p *provider) last() *server.Request {
	p.t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.requests) == 0 {
		p.t.Fatalf("nobody has called %s", p.contract.Name)
	}
	return p.requests[len(p.requests)-1]
}

// sample returns an answer that the contract allows.
func (p *provider) sample(id string, status int) sample.Message {
	p.t.Helper()
	operation, _ := p.contract.Operation(id)
	made, err := sample.Answer(operation, status)
	if err != nil {
		p.t.Fatal(err)
	}
	return made
}

// answers lets an operation answer with a sample, and returns its text.
func (p *provider) answers(id string, status int) string {
	p.t.Helper()
	made := p.sample(id, status)
	p.on(id, func(context.Context, *server.Request) (*server.Answer, error) {
		return &server.Answer{Status: status, Raw: made.Body, MediaType: made.MediaType}, nil
	})
	return string(made.Body)
}

// refuses lets an operation refuse everything with a reason that every component has.
func (p *provider) refuses(id, reason string, options ...problem.Option) {
	p.on(id, func(context.Context, *server.Request) (*server.Answer, error) {
		return nil, p.catalogue.New(reason, options...)
	})
}

// refusing returns a handler that refuses everything with a code that only its component has.
func refusing(class problem.Class, status int, code, title string) server.Handler {
	return func(context.Context, *server.Request) (*server.Answer, error) {
		return nil, &problem.Problem{
			Type: "urn:mycelvion:problem:" + string(class), Title: title, Status: status, Code: code, Class: class,
		}
	}
}

// tells lets an operation send events, each a name and its text, and then end with an error or with none.
func (p *provider) tells(id string, end error, events ...string) {
	p.on(id, func(context.Context, *server.Request) (*server.Answer, error) {
		return server.Stream(func(stream *server.Events) error {
			for event := range slices.Chunk(events, 2) {
				if err := stream.Send(event[0], jsontext.Value(event[1])); err != nil {
					return err
				}
			}
			return end
		}), nil
	})
}
