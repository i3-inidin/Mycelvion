// Tests of every check a request passes, with real connections between two components.

package server_test

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

//go:embed testdata/k09.test.v1.json
var testContract []byte

type note struct {
	Text string `json:"text"`
}

// component is a running test component with a contract of its own.
type component struct {
	t            *testing.T
	installation *servicetest.Installation
	address      string
	reached      atomic.Int32
	records      chan server.Record
}

// start serves the test contract. A handler that is not given answers with a fixed note.
func start(t *testing.T, change func(*server.Settings)) *component {
	t.Helper()
	started := &component{t: t, installation: servicetest.New(t), records: make(chan server.Record, 100)}
	answer := func(context.Context, *server.Request) (*server.Answer, error) {
		started.reached.Add(1)
		return server.JSON(http.StatusOK, note{"hello"}), nil
	}
	settings := server.Settings{
		Catalogue: servicetest.Catalogue(t, "k09"),
		Provided: []server.Provided{{
			Contract: contract.MustLoad(testContract),
			Handlers: server.Handlers{
				"readOpen": answer, "readNote": answer, "deleteNote": answer, "writeNote": answer,
			},
		}},
		Verifier: &callctx.Verifier{
			Issuer: "https://k02.test", Audience: "k09",
			Keys: func(context.Context) (jose.KeySet, error) { return jose.NewKeySet() },
		},
		Observe:   func(record server.Record) { started.records <- record },
		BodyLimit: 200,
	}
	if change != nil {
		change(&settings)
	}
	started.address = started.installation.Serve("k09", settings)
	return started
}

// call sends a request as a component and returns the status and the error code.
func (c *component) call(caller, method, path, body string, change func(*http.Request)) (int, string) {
	c.t.Helper()
	status, received := c.exchange(caller, method, path, body, change)
	if received == nil {
		return status, ""
	}
	return status, received.Code
}

// exchange sends a request as a component and returns the status and the problem, if it is one.
func (c *component) exchange(
	caller, method, path, body string, change func(*http.Request),
) (int, *problem.Problem) {
	c.t.Helper()
	request, err := http.NewRequestWithContext(c.t.Context(), method, c.address+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	callctx.NewCall("operations").Write(request.Header)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if change != nil {
		change(request)
	}
	transport := c.installation.Identity(caller).Transport("k09")
	defer transport.CloseIdleConnections()
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < http.StatusBadRequest {
		return response.StatusCode, nil
	}
	received, err := problem.Read(response)
	if err != nil {
		c.t.Fatal(err)
	}
	return response.StatusCode, received
}

func TestEveryCheckHasItsOwnCode(t *testing.T) {
	running := start(t, nil)
	without := func(name string) func(*http.Request) {
		return func(request *http.Request) { request.Header.Del(name) }
	}
	cases := []struct {
		name, caller, method, path, body string
		change                           func(*http.Request)
		code                             string
	}{
		{"accepted", "k05", "GET", "/v1/notes/1", "", nil, ""},
		{"unknown operation", "k05", "GET", "/v1/nothing", "", nil, "k09.invalid.not_found"},
		{"other method", "k05", "PUT", "/v1/notes/1", "", nil, "k09.invalid.not_found"},
		{"no consumer", "k07", "GET", "/v1/notes/1", "", nil, "k09.forbidden.edge"},
		{"no purpose", "k05", "GET", "/v1/notes/1", "", without("Mycelvion-Purpose"), "k09.invalid.context"},
		{"no run", "k05", "GET", "/v1/notes/1", "", without("Mycelvion-Run"), "k09.invalid.context"},
		{"no trace", "k05", "GET", "/v1/notes/1", "", without("Traceparent"), "k09.invalid.context"},
		{"too late", "k05", "GET", "/v1/notes/1", "", func(request *http.Request) {
			request.Header.Set("Mycelvion-Deadline", "2026-01-01T00:00:00.000Z")
		}, "k09.unavailable.deadline"},
		{"token is needed", "k05", "DELETE", "/v1/notes/1", "", nil, "k09.forbidden.identity"},
		{"token is not one", "k05", "GET", "/v1/notes/1", "", func(request *http.Request) {
			request.Header.Set("Authorization", "Bearer nothing")
		}, "k09.forbidden.identity"},
		{"parameter too long", "k05", "GET", "/v1/notes/" + strings.Repeat("a", 30), "", nil, "k09.invalid.request"},
		{"body missing", "k05", "POST", "/v1/notes", "", nil, "k09.invalid.request"},
		{"unknown field", "k05", "POST", "/v1/notes", `{"text":"a","more":1}`, nil, "k09.invalid.request"},
		{"body too large", "k05", "POST", "/v1/notes", strings.Repeat("a", 300), nil, "k09.invalid.request"},
		{"header too long", "k05", "GET", "/v1/notes/1", "", func(request *http.Request) {
			request.Header.Set("X-Long", strings.Repeat("a", 17<<10))
		}, "k09.invalid.request"},
		{"not built", "k05", "GET", "/v1/later", "", nil, "k09.unavailable.not_built"},
		{"own answer breaks the contract", "k05", "POST", "/v1/notes", `{"text":"a"}`, nil, "k09.internal.unexpected"},
	}
	for _, each := range cases {
		t.Run(each.name, func(t *testing.T) {
			_, code := running.call(each.caller, each.method, each.path, each.body, each.change)
			if code != each.code {
				t.Errorf("code %q, expected %q", code, each.code)
			}
			if record := <-running.records; record.Code != each.code {
				t.Errorf("the record says %q", record.Code)
			}
		})
	}
	if reached := running.reached.Load(); reached != 2 {
		t.Errorf("%d requests reached a handler, expected the accepted one and the one with the wrong answer", reached)
	}
}

func TestAnonymousOperationNeedsNoCertificate(t *testing.T) {
	running := start(t, nil)
	status, code := running.call("k07", "GET", "/v1/open", "", func(request *http.Request) {
		request.Header.Del("Mycelvion-Run")
	})
	if status != http.StatusOK {
		t.Errorf("status %d, code %q", status, code)
	}
}

// halted is a gate that is closed.
type halted struct{ catalogue *problem.Catalogue }

func (h halted) Check(callctx.Call) *problem.Problem { return h.catalogue.New("halted.halt") }

func TestHaltedComponentStartsNothing(t *testing.T) {
	running := start(t, func(settings *server.Settings) { settings.Gate = halted{settings.Catalogue} })
	if _, code := running.call("k05", "GET", "/v1/notes/1", "", nil); code != "k09.halted.halt" {
		t.Errorf("code %q", code)
	}
	if running.reached.Load() != 0 {
		t.Error("the handler ran during a halt")
	}
}

func TestSomeOperationsRunDuringAHalt(t *testing.T) {
	running := start(t, func(settings *server.Settings) {
		settings.Gate = halted{settings.Catalogue}
		settings.Provided[0].DuringHalt = []string{"readNote"}
	})
	if status, code := running.call("k05", "GET", "/v1/notes/1", "", nil); status != http.StatusOK {
		t.Errorf("status %d, code %q", status, code)
	}
	if _, code := running.call("k05", "GET", "/v1/later", "", nil); code != "k09.halted.halt" {
		t.Errorf("code %q", code)
	}
}

func TestOperationsCanHaveCallersOfTheirOwn(t *testing.T) {
	running := start(t, nil)
	if _, code := running.call("k07", "GET", "/v1/changes/count", "", nil); code != "k09.unavailable.not_built" {
		t.Errorf("the operation refuses its own consumer with %q", code)
	}
	if _, code := running.call("k05", "GET", "/v1/changes/count", "", nil); code != "k09.forbidden.edge" {
		t.Errorf("a consumer of the contract gets %q", code)
	}
}

// recorder keeps the refusals it gets, or cannot write.
type recorder struct {
	catalogue *problem.Catalogue
	broken    bool
	refusals  []server.Refusal
	runs      []wire.ID
}

func (r *recorder) Refused(ctx context.Context, refusal server.Refusal) (wire.EvidenceRef, error) {
	if r.broken {
		return wire.EvidenceRef{}, r.catalogue.New("halted.evidence")
	}
	call, _ := callctx.From(ctx)
	r.refusals, r.runs = append(r.refusals, refusal), append(r.runs, call.Run)
	return wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("entry"))}, nil
}

func TestTheReasonOfARefusalIsRecordedFirst(t *testing.T) {
	kept := &recorder{}
	running := start(t, func(settings *server.Settings) { settings.Recorder = kept })
	_, refused := running.exchange("k07", "GET", "/v1/notes/1", "", nil)
	record := <-running.records
	want := server.Refusal{Operation: "readNote", Caller: "k07", Code: "k09.forbidden.edge"}
	if len(kept.refusals) != 1 || kept.refusals[0] != want || string(kept.runs[0]) != record.Run {
		t.Fatalf("recorded %+v in runs %v", kept.refusals, kept.runs)
	}
	if refused.Evidence == nil || refused.Evidence.Sequence != 7 {
		t.Errorf("the answer refers to %v", refused.Evidence)
	}
	for _, path := range []string{"/v1/nothing", "/v1/notes/" + strings.Repeat("a", 30)} {
		running.call("k05", "GET", path, "", nil)
	}
	if len(kept.refusals) != 1 {
		t.Errorf("errors that need no entry were recorded: %+v", kept.refusals[1:])
	}
}

func TestNoRefusalWithoutEvidence(t *testing.T) {
	running := start(t, func(settings *server.Settings) {
		settings.Recorder = &recorder{catalogue: settings.Catalogue, broken: true}
	})
	if _, code := running.call("k07", "GET", "/v1/notes/1", "", nil); code != "k09.halted.evidence" {
		t.Errorf("code %q", code)
	}
}

func TestTokensThatCannotBeVerifiedHalt(t *testing.T) {
	running := start(t, func(settings *server.Settings) {
		settings.Verifier.Keys = func(context.Context) (jose.KeySet, error) {
			return jose.KeySet{}, errors.New("K18 does not answer")
		}
	})
	_, code := running.call("k05", "DELETE", "/v1/notes/1", "", func(request *http.Request) {
		request.Header.Set("Authorization", "Bearer a.b.c")
	})
	if code != "k09.halted.provider" {
		t.Errorf("code %q", code)
	}
}

func TestFullComponentRefusesAtOnce(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	running := start(t, func(settings *server.Settings) {
		settings.InFlight = 1
		settings.Provided[0].Handlers["readNote"] = func(context.Context, *server.Request) (*server.Answer, error) {
			close(entered)
			<-release
			return server.JSON(http.StatusOK, note{"slow"}), nil
		}
	})
	first := make(chan int, 1)
	go func() {
		status, _ := running.call("k05", "GET", "/v1/notes/1", "", nil)
		first <- status
	}()
	<-entered
	if status, code := running.call("k05", "GET", "/v1/notes/2", "", nil); code != "k09.unavailable.overloaded" {
		t.Errorf("status %d, code %q", status, code)
	}
	close(release)
	if status := <-first; status != http.StatusOK {
		t.Errorf("the running request ended with %d", status)
	}
}

func TestFailingHandlersGiveAnError(t *testing.T) {
	for name, handler := range map[string]server.Handler{
		"unknown error": func(context.Context, *server.Request) (*server.Answer, error) {
			return nil, errors.New("disk on fire")
		},
		"panic": func(context.Context, *server.Request) (*server.Answer, error) { panic("broken") },
		"nothing": func(context.Context, *server.Request) (*server.Answer, error) {
			return nil, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			running := start(t, func(settings *server.Settings) { settings.Provided[0].Handlers["readNote"] = handler })
			if _, code := running.call("k05", "GET", "/v1/notes/1", "", nil); code != "k09.internal.unexpected" {
				t.Errorf("code %q", code)
			}
		})
	}
}

func TestStreamSendsEventsUntilTheCallerLeaves(t *testing.T) {
	ended := make(chan struct{})
	running := start(t, func(settings *server.Settings) {
		settings.Provided[0].Handlers["watchNotes"] = func(context.Context, *server.Request) (*server.Answer, error) {
			return server.Stream(func(events *server.Events) error {
				defer close(ended)
				if events.Send("other", note{"first"}) == nil || events.Send("note", 7) == nil {
					return errors.New("an event outside the contract was sent")
				}
				if err := errors.Join(events.Send("note", note{"first"}), events.KeepAlive()); err != nil {
					return err
				}
				<-events.Context().Done()
				return nil
			}), nil
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, running.address+"/v1/changes", nil)
	if err != nil {
		t.Fatal(err)
	}
	callctx.NewCall("operations").Write(request.Header)
	response, err := (&http.Client{Transport: running.installation.Identity("k05").Transport("k09")}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	lines := bufio.NewReader(response.Body)
	var text strings.Builder
	for range 5 {
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		text.WriteString(line)
	}
	if want := "event: note\ndata: {\"text\":\"first\"}\n\n: keep-alive\n\n"; text.String() != want {
		t.Errorf("stream %q", text.String())
	}
	cancel()
	<-ended
	_, _ = io.Copy(io.Discard, response.Body)
}

func TestSettingsMustFitTheContract(t *testing.T) {
	provided := []server.Provided{{Contract: contract.MustLoad(testContract)}}
	if _, err := server.New(server.Settings{Provided: provided}); err == nil {
		t.Error("a contract with tokens is served without a verifier")
	}
	provided[0].Handlers = server.Handlers{"readNotes": nil}
	if _, err := server.New(server.Settings{Provided: provided, Verifier: &callctx.Verifier{}}); err == nil {
		t.Error("a handler for an unknown operation is accepted")
	}
}
