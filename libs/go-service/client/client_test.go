// Tests of calls between two components: what is passed on, which errors come back, and that a
// provider's mistake never looks like an answer.

package client_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

const testContract = `{"contract": "k09.test.v1", "version": "0.1.0", "consumers": ["all"], "operations": [
 {"id": "read", "method": "GET", "path": "/v1/notes", "security": [["mtls"]], "parameters": [], "request": null,
  "responses": {"200": {"application/json": "note"}}},
 {"id": "write", "method": "POST", "path": "/v1/notes", "security": [["mtls"]], "parameters": [],
  "request": {"required": true, "content": {"application/json": "note"}},
  "responses": {"201": {"application/json": "note"}}},
 {"id": "watch", "method": "GET", "path": "/v1/changes", "security": [["mtls"]], "parameters": [], "request": null,
  "responses": {"200": {"text/event-stream": "note"}}, "events": {"note": "note", "error": "problem"}},
 {"id": "grant", "method": "POST", "path": "/v1/grants", "security": [["mtls"]], "parameters": [], "request": null,
  "responses": {"200": {"application/json": "note"}, "400": {"application/json": "note"},
   "503": {"application/json": "note"}}},
 {"id": "delete", "method": "DELETE", "path": "/v1/notes", "security": [["accessToken", "mtls"]], "parameters": [],
  "request": null, "responses": {"204": {}}},
 {"id": "share", "method": "PUT", "path": "/v1/notes", "security": [["mtls"], ["accessToken", "mtls"]],
  "parameters": [], "request": null, "responses": {"200": {"application/json": "note"}}}],
 "schemas": {"$schema": "https://json-schema.org/draft/2020-12/schema",
  "$defs": {"note": {"type": "object", "required": ["text"], "properties": {"text": {"type": "string"}}},
   "problem": {"type": "object", "required": ["code"]}}}}`

type note struct {
	Text string `json:"text"`
}

// provider starts k09 with one handler for all operations and returns a client of k05 for it.
func provider(t *testing.T, handler server.Handler, failure string) *client.Client {
	t.Helper()
	installation, provided := servicetest.New(t), contract.MustLoad([]byte(testContract))
	address := installation.Serve("k09", server.Settings{
		Catalogue: servicetest.Catalogue(t, "k09"),
		Verifier:  &callctx.Verifier{},
		Provided: []server.Provided{{
			Contract: provided, Handlers: server.Handlers{"read": handler, "write": handler},
		}},
	})
	return installation.Client("k05", client.Provider{
		Workload: "k09", Address: address, Contract: provided, Failure: failure,
	}, nil)
}

// codeOf returns the code of an error, or an empty text.
func codeOf(t *testing.T, err error) (string, *problem.Problem) {
	t.Helper()
	if err == nil {
		return "", nil
	}
	known, isProblem := problem.As(err)
	if !isProblem {
		t.Fatalf("not a problem: %v", err)
	}
	return known.Code, known
}

func TestCallPassesTheContextOnAndDecodesTheAnswer(t *testing.T) {
	seen := make(chan callctx.Call, 1)
	calls := provider(t, func(_ context.Context, request *server.Request) (*server.Answer, error) {
		seen <- request.Call
		var received note
		if err := request.Decode(&received); err != nil {
			return nil, err
		}
		return server.JSON(http.StatusCreated, note{received.Text + " back"}), nil
	}, "")
	call := callctx.NewCall("answer-question")
	call.Deadline = time.Now().Add(5 * time.Second)
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()
	var got note
	if _, err := calls.Call(ctx, "write", client.Input{Body: note{"there and"}}, &got); err != nil {
		t.Fatal(err)
	}
	if got.Text != "there and back" {
		t.Errorf("answer %q", got.Text)
	}
	passed := <-seen
	sameRun := passed.Run == call.Run && passed.Trace.ID == call.Trace.ID
	if passed.Caller != "k05" || passed.Purpose != call.Purpose || !sameRun {
		t.Errorf("context %+v was not passed on", passed)
	}
	if passed.Deadline.IsZero() || passed.Deadline.After(call.Deadline) {
		t.Errorf("deadline %s, the caller has until %s", passed.Deadline, call.Deadline)
	}
}

func TestProviderErrorsKeepTheirOrigin(t *testing.T) {
	cases := []struct{ provider, failure, own string }{
		{"forbidden.denied", "", "k05.forbidden.denied"},
		{"unavailable.not_built", "", "k05.unavailable.not_built"},
		{"unavailable.deadline", "", "k05.unavailable.deadline"},
		{"halted.halt", "", "k05.halted.provider"},
		{"halted.evidence", "halted.evidence", "k05.halted.evidence"},
		{"internal.unexpected", "", "k05.unavailable.provider"},
		{"internal.unexpected", "halted.evidence", "k05.halted.evidence"},
		{"invalid.request", "", "k05.internal.unexpected"},
	}
	for _, each := range cases {
		t.Run(each.provider+" "+each.failure, func(t *testing.T) {
			catalogue := servicetest.Catalogue(t, "k09")
			calls := provider(t, func(context.Context, *server.Request) (*server.Answer, error) {
				return nil, catalogue.New(each.provider)
			}, each.failure)
			_, err := calls.Call(servicetest.Run(t), "read", client.Input{}, nil)
			code, known := codeOf(t, err)
			if code != each.own {
				t.Fatalf("code %q, expected %q", code, each.own)
			}
			if known.Origin.Code != "k09."+each.provider || len(known.Hops) != 1 || known.Hops[0].Operation != "read" {
				t.Errorf("origin %+v, hops %+v", known.Origin, known.Hops)
			}
			if known.Provider != "k09" {
				t.Errorf("the component that failed is %q", known.Provider)
			}
			if received, found := client.Received(err); !found || received.Code != "k09."+each.provider {
				t.Error("the provider's own answer is not available")
			}
		})
	}
}

func TestBrokenAnswersAreNotUsed(t *testing.T) {
	answers := map[string]http.HandlerFunc{
		"wrong fields": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"title":"x"}`))
		},
		"other type": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html></html>`))
		},
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/v1/elsewhere", http.StatusFound)
		},
		"error that is no problem": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "bad gateway", http.StatusBadGateway)
		},
	}
	for name, handler := range answers {
		t.Run(name, func(t *testing.T) {
			installation := servicetest.New(t)
			calls := installation.Client("k05", client.Provider{
				Workload: "k09",
				Address:  installation.Listen("k09", true, handler),
				Contract: contract.MustLoad([]byte(testContract)),
			}, nil)
			var got note
			_, err := calls.Call(servicetest.Run(t), "read", client.Input{}, &got)
			if code, _ := codeOf(t, err); code != "k05.internal.bad_response" || got.Text != "" {
				t.Errorf("code %q, decoded %q", code, got.Text)
			}
		})
	}
}

// An error answer that ends in the middle says that the provider has stopped, not that it breaks the contract.
func TestAnAnswerThatStopsIsNone(t *testing.T) {
	for _, mediaType := range []string{problem.ContentType, "application/json"} {
		installation := servicetest.New(t)
		calls := installation.Client("k05", client.Provider{
			Workload: "k09",
			Address: installation.Listen("k09", true, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", mediaType)
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"code":`))
				_ = http.NewResponseController(w).Flush()
				panic(http.ErrAbortHandler)
			})),
			Contract: contract.MustLoad([]byte(testContract)),
		}, nil)
		_, err := calls.Call(servicetest.Run(t), "read", client.Input{}, nil)
		if code, _ := codeOf(t, err); code != "k05.unavailable.provider" {
			t.Errorf("%s: code %q", mediaType, code)
		}
	}
}

func TestOneRepeatOnlyWhereItIsSafe(t *testing.T) {
	cases := []struct {
		name, operation string
		input           client.Input
		busy, calls     int32
		code            string
	}{
		{"read", "read", client.Input{}, 1, 2, ""},
		{"read that stays busy", "read", client.Input{}, 9, 2, "k05.unavailable.provider"},
		{"write", "write", client.Input{Body: note{"a"}}, 1, 1, "k05.unavailable.provider"},
		{"write with a key", "write", client.Input{
			Body: note{"a"}, Header: http.Header{"Idempotency-Key": {"1"}},
		}, 1, 2, ""},
	}
	for _, each := range cases {
		t.Run(each.name, func(t *testing.T) {
			t.Parallel()
			var reached atomic.Int32
			catalogue := servicetest.Catalogue(t, "k09")
			calls := provider(t, func(_ context.Context, request *server.Request) (*server.Answer, error) {
				if reached.Add(1) <= each.busy {
					return nil, catalogue.New("unavailable.overloaded")
				}
				status := map[string]int{"read": http.StatusOK, "write": http.StatusCreated}[request.Operation.ID]
				return server.JSON(status, note{"done"}), nil
			}, "")
			_, err := calls.Call(servicetest.Run(t), each.operation, each.input, nil)
			if code, _ := codeOf(t, err); code != each.code || reached.Load() != each.calls {
				t.Errorf("code %q after %d calls, expected %q after %d", code, reached.Load(), each.code, each.calls)
			}
		})
	}
}

func TestTimeThatRanOutIsNamed(t *testing.T) {
	calls := provider(t, func(ctx context.Context, _ *server.Request) (*server.Answer, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, "")
	call := callctx.NewCall("operations")
	call.Deadline = time.Now().Add(300 * time.Millisecond)
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()
	_, err := calls.Call(ctx, "read", client.Input{}, nil)
	if code, _ := codeOf(t, err); code != "k05.unavailable.deadline" {
		t.Errorf("code %q", code)
	}
}

func TestAnErrorDoesNotShowTheQuery(t *testing.T) {
	calls := servicetest.New(t).Client("k05", client.Provider{
		Workload: "k09", Address: "https://127.0.0.1:1", Contract: contract.MustLoad([]byte(testContract)),
	}, nil)
	_, err := calls.Call(servicetest.Run(t), "read", client.Input{Query: url.Values{"of": {"nobody-else"}}}, nil)
	if err == nil || strings.Contains(err.Error(), "nobody-else") {
		t.Errorf("the log gets %v", err)
	}
}

func TestCallsThatCannotBeMadeAreErrors(t *testing.T) {
	installation := servicetest.New(t)
	calls := installation.Client("k05", client.Provider{
		Workload: "k09", Address: "https://127.0.0.1:1", Contract: contract.MustLoad([]byte(testContract)),
	}, nil)
	cases := []struct {
		name, operation, code, failed string
		ctx                           context.Context
	}{
		{"nobody answers", "read", "k05.unavailable.provider", "k09", servicetest.Run(t)},
		{"unknown operation", "readAll", "k05.internal.unexpected", "", servicetest.Run(t)},
		{"no run", "read", "k05.internal.unexpected", "", t.Context()},
		{"no source of tokens", "delete", "k05.internal.unexpected", "", servicetest.Run(t)},
	}
	for _, each := range cases {
		t.Run(each.name, func(t *testing.T) {
			_, err := calls.Call(each.ctx, each.operation, client.Input{}, nil)
			code, known := codeOf(t, err)
			if code != each.code {
				t.Fatalf("code %q, expected %q", code, each.code)
			}
			if known.Provider != each.failed {
				t.Errorf("the component that failed is %q, expected %q", known.Provider, each.failed)
			}
		})
	}
}
