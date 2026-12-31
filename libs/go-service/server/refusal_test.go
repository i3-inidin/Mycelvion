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
}
