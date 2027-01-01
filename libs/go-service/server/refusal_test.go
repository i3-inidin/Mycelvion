// Tests of errors in the form that an operation has for them.

package server_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ownForm is the form of a standard that knows nothing of problems.
func ownForm(failure *problem.Problem) *server.Answer {
	switch {
	case failure.HasReason("invalid.request"):
		return server.JSON(http.StatusBadRequest, note{"refused"})
	case failure.HasReason("forbidden.edge"):
		return server.JSON(http.StatusTeapot, note{"no such status"})
	}
	return nil
}

func TestAnOperationHasItsOwnFormOfErrors(t *testing.T) {
	kept := &recorder{}
	running := start(t, func(settings *server.Settings) {
		settings.Recorder = kept
		settings.Provided[0].Forms = map[string]server.Form{"writeNote": ownForm}
	})
	cases := []struct {
		name, caller, body string
		status             int
		mediaType, code    string
	}{
		{"in its own form", "k05", `{"more":1}`, http.StatusBadRequest, "application/json", "k09.invalid.request"},
		{"form outside the contract", "k07", `{"text":"a"}`, http.StatusForbidden, problem.ContentType,
			"k09.forbidden.edge"},
		{"no form for it", "k05", `{"text":"a"}`, http.StatusInternalServerError, problem.ContentType,
			"k09.internal.unexpected"},
	}
	for _, each := range cases {
		t.Run(each.name, func(t *testing.T) {
			status, mediaType, body := running.write(each.caller, each.body)
			if status != each.status || mediaType != each.mediaType {
				t.Errorf("status %d, %s: %s", status, mediaType, body)
			}
			if own := body == `{"text":"refused"}`; own != (each.status == http.StatusBadRequest) {
				t.Errorf("body %s", body)
			}
			if record := <-running.records; record.Code != each.code || record.Status != each.status {
				t.Errorf("the record says %q with status %d", record.Code, record.Status)
			}
		})
	}
	recorded := make([]string, len(kept.refusals))
	for index, refusal := range kept.refusals {
		recorded[index] = refusal.Code
	}
	if want := []string{"k09.forbidden.edge", "k09.internal.unexpected"}; !slices.Equal(recorded, want) {
		t.Errorf("recorded %v", recorded)
	}
}

func TestAMalformedValueThatTheSchemaAllowsIsAMistakeOfTheCaller(t *testing.T) {
	cases := []struct {
		name, body string
		into       any
		code       string
	}{
		{"a hash that is too short", `{"text":"sha256:a"}`, &struct {
			Text wire.Hash `json:"text"`
		}{}, "k09.invalid.request"},
		{"a contract that the component does not know", `{"text":"a"}`, &struct {
			Text int `json:"text"`
		}{}, "k09.internal.unexpected"},
	}
	for _, each := range cases {
		t.Run(each.name, func(t *testing.T) {
			running := start(t, func(settings *server.Settings) {
				settings.Provided[0].Handlers["writeNote"] = func(
					_ context.Context, request *server.Request,
				) (*server.Answer, error) {
					return nil, request.Decode(each.into)
				}
			})
			_, received := running.exchange("k05", http.MethodPost, "/v1/notes", each.body, nil)
			if received == nil || received.Code != each.code {
				t.Fatalf("answered with %v and not with %q", received, each.code)
			}
			// The detail is the text of the error, which the log has as well.
			if place := strings.HasSuffix(received.Detail, ": /text"); place != (each.code == "k09.invalid.request") ||
				strings.Contains(received.Detail, "sha256") {
				t.Errorf("the detail is %q", received.Detail)
			}
		})
	}
}

func TestARequestForSomethingUnknownCanHaveAFormOfItsOwn(t *testing.T) {
	kept := &recorder{}
	running := start(t, func(settings *server.Settings) {
		// This reason asks for an entry, which a stranger must not get.
		settings.Recorder, settings.Unknown = kept, "forbidden.edge"
		settings.UnknownForm = func(request *http.Request) server.Form {
			if request.URL.Path != "/page" {
				return nil
			}
			return func(failure *problem.Problem) *server.Answer {
				return &server.Answer{Status: failure.Status, MediaType: "text/html", Raw: []byte("<p>nothing</p>")}
			}
		}
	})
	transport := running.installation.Identity("k05").Transport("k09")
	defer transport.CloseIdleConnections()
	for path, expected := range map[string]string{"/page": "text/html", "/other": problem.ContentType} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, running.address+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := (&http.Client{Transport: transport}).Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusForbidden || response.Header.Get("Content-Type") != expected {
			t.Errorf("%s: status %d, %s", path, response.StatusCode, response.Header.Get("Content-Type"))
		}
		record := <-running.records
		if record.Code != "k09.forbidden.edge" || record.Run == "" ||
			response.Header.Get(callctx.HeaderRun) != record.Run {
			t.Errorf("%s: the record says %q in the run %q", path, record.Code, record.Run)
		}
	}
	if len(kept.refusals) != 0 {
		t.Errorf("recorded %v", kept.refusals)
	}
}

func TestAFormKnowsTheRun(t *testing.T) {
	running := start(t, func(settings *server.Settings) {
		settings.Provided[0].Forms = map[string]server.Form{"writeNote": func(failure *problem.Problem) *server.Answer {
			return server.JSON(http.StatusBadRequest, note{lastOf(string(failure.Run))})
		}}
	})
	_, _, body := running.write("k05", `{"more":1}`)
	if record := <-running.records; record.Run == "" || body != `{"text":"`+lastOf(record.Run)+`"}` {
		t.Errorf("the form says %s in the run %s", body, record.Run)
	}
}

// The request is refused before its handler sees it, and the form knows it all the same.
func TestAFormCanDependOnTheRequest(t *testing.T) {
	running := start(t, func(settings *server.Settings) {
		settings.Provided[0].FormFor = map[string]func(*http.Request) server.Form{
			"writeNote": func(request *http.Request) server.Form {
				return func(*problem.Problem) *server.Answer {
					return server.JSON(http.StatusBadRequest, note{request.URL.Path})
				}
			},
		}
	})
	status, _, body := running.write("k05", `{"more":1}`)
	if status != http.StatusBadRequest || body != `{"text":"/v1/notes"}` {
		t.Errorf("status %d, the form says %s", status, body)
	}
}

// A caller without a certificate is refused by the checks before the handler too, so its form cannot be the
// work of the handler.
func TestACallerWithoutACertificateHasAFormOfItsOwn(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	says := func(text string) map[string]server.Form {
		return map[string]server.Form{"readOpen": func(*problem.Problem) *server.Answer {
			return server.JSON(http.StatusServiceUnavailable, note{text})
		}}
	}
	running := start(t, func(settings *server.Settings) {
		settings.InFlight = 1
		settings.Provided[0].Forms, settings.Provided[0].Strangers = says("too busy"), says("not now")
		settings.Provided[0].Handlers["readNote"] = func(context.Context, *server.Request) (*server.Answer, error) {
			close(entered)
			<-release
			return server.JSON(http.StatusOK, note{"slow"}), nil
		}
	})
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		running.call("k05", "GET", "/v1/notes/1", "", nil)
	}()
	<-entered
	known, stranger := running.installation.Identity("k05").Transport("k09"), running.stranger()
	defer known.CloseIdleConnections()
	defer stranger.CloseIdleConnections()
	for transport, expected := range map[*http.Transport]string{known: "too busy", stranger: "not now"} {
		if status, body := running.open(transport); status != http.StatusServiceUnavailable ||
			body != `{"text":"`+expected+`"}` {
			t.Errorf("status %d, %s instead of %s", status, body, expected)
		}
	}
	close(release)
	<-ended
}

// open calls readOpen over a connection and returns the answer as it came.
func (c *component) open(transport *http.Transport) (int, string) {
	c.t.Helper()
	request, err := http.NewRequestWithContext(c.t.Context(), http.MethodGet, c.address+"/v1/open", nil)
	if err != nil {
		c.t.Fatal(err)
	}
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	read, err := io.ReadAll(response.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return response.StatusCode, string(read)
}

// lastOf returns the end of a run, because a note is short.
func lastOf(run string) string { return run[max(0, len(run)-12):] }

// write calls writeNote and returns the answer as it came.
func (c *component) write(caller, body string) (status int, mediaType, content string) {
	c.t.Helper()
	request, err := http.NewRequestWithContext(c.t.Context(), http.MethodPost, c.address+"/v1/notes",
		strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	callctx.NewCall("operations").Write(request.Header)
	request.Header.Set("Content-Type", "application/json")
	transport := c.installation.Identity(caller).Transport("k09")
	defer transport.CloseIdleConnections()
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	read, err := io.ReadAll(response.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return response.StatusCode, response.Header.Get("Content-Type"), string(read)
}

func TestACallerThatLeavesIsNoFailure(t *testing.T) {
	entered, kept := make(chan struct{}), &recorder{}
	running := start(t, func(settings *server.Settings) {
		settings.Recorder = kept
		waiting := func(ctx context.Context, _ *server.Request) (*server.Answer, error) {
			close(entered)
			<-ctx.Done()
			return nil, fmt.Errorf("read the note: %w", ctx.Err())
		}
		settings.Provided[0].Handlers["readNote"] = waiting
	})
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	go func() {
		<-entered
		leave()
	}()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, running.address+"/v1/notes/1", nil)
	if err != nil {
		t.Fatal(err)
	}
	callctx.NewCall("operations").Write(request.Header)
	transport := running.installation.Identity("k05").Transport("k09")
	defer transport.CloseIdleConnections()
	if response, err := (&http.Client{Transport: transport}).Do(request); err == nil {
		_ = response.Body.Close()
		t.Fatalf("the caller got status %d", response.StatusCode)
	}
	if record := <-running.records; record.Code != "" || record.Status != 0 || len(kept.refusals) != 0 {
		t.Errorf("the record says %q with status %d, recorded %+v", record.Code, record.Status, kept.refusals)
	}
}

func TestAFormNeedsAnOperation(t *testing.T) {
	provided := []server.Provided{{
		Contract: contract.MustLoad(testContract), Forms: map[string]server.Form{"readNotes": ownForm},
	}}
	if _, err := server.New(server.Settings{Provided: provided, Verifier: &callctx.Verifier{}}); err == nil {
		t.Error("a form for an unknown operation is accepted")
	}
	provided[0].Strangers, provided[0].Forms = provided[0].Forms, nil
	if _, err := server.New(server.Settings{Provided: provided, Verifier: &callctx.Verifier{}}); err == nil {
		t.Error("a form for strangers and an unknown operation is accepted")
	}
}
