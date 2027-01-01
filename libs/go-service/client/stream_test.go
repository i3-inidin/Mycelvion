// Tests of streams and of errors in a form of the contract's own.

package client_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

// played returns a client of k05 for a provider k09 that is only a handler.
func played(t *testing.T, handler http.HandlerFunc) *client.Client {
	t.Helper()
	installation := servicetest.New(t)
	return installation.Client("k05", client.Provider{
		Workload: "k09",
		Address:  installation.Listen("k09", true, handler),
		Contract: contract.MustLoad([]byte(testContract)),
	}, nil)
}

// stream returns a handler that sends a text as a stream and then waits for the caller to leave.
func stream(text string, wait bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, text)
		_ = http.NewResponseController(w).Flush()
		if wait {
			<-r.Context().Done()
		}
	}
}

func TestWatchHandsOnTheEventsOfTheContract(t *testing.T) {
	calls := played(t, stream(": hello\n\nevent: note\ndata: {\"text\":\"first\"}\n\n"+
		"event: later\ndata: unknown\n\nevent: note\ndata: {\ndata: \"text\":\"second\"}\n\n", false))
	var seen []string
	err := calls.Watch(servicetest.Run(t), "watch", client.Input{}, time.Minute, func(name string, data []byte) error {
		seen = append(seen, name+" "+string(data))
		return nil
	})
	if code, _ := codeOf(t, err); code != "k05.unavailable.provider" {
		t.Errorf("the end of the stream gives %q", code)
	}
	if want := []string{`note {"text":"first"}`, "note {\n\"text\":\"second\"}"}; !slices.Equal(seen, want) {
		t.Errorf("events %q", seen)
	}
}

func TestBrokenStreamsEnd(t *testing.T) {
	html := func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html></html>") }
	for name, each := range map[string]struct {
		handler http.HandlerFunc
		code    string
	}{
		"event outside the contract": {stream("event: note\ndata: {}\n\n", true), "k05.internal.bad_response"},
		"no stream":                  {html, "k05.internal.bad_response"},
		"silence":                    {stream("event: note\n", true), "k05.unavailable.provider"},
	} {
		t.Run(name, func(t *testing.T) {
			started := time.Now()
			err := played(t, each.handler).Watch(servicetest.Run(t), "watch", client.Input{}, 300*time.Millisecond,
				func(string, []byte) error { return errors.New("an event arrived") })
			if code, _ := codeOf(t, err); code != each.code || time.Since(started) > 5*time.Second {
				t.Errorf("code %q after %s", code, time.Since(started))
			}
		})
	}
}

func TestWatchEndsWithTheErrorOfTheCaller(t *testing.T) {
	enough := errors.New("enough")
	err := played(t, stream("event: note\ndata: {\"text\":\"a\"}\n\n", true)).Watch(
		servicetest.Run(t), "watch", client.Input{}, time.Minute, func(string, []byte) error { return enough })
	if !errors.Is(err, enough) {
		t.Errorf("got %v", err)
	}
	refusing := provider(t, func(context.Context, *server.Request) (*server.Answer, error) { return nil, enough }, "")
	err = refusing.Watch(servicetest.Run(t), "watch", client.Input{}, time.Minute, nil)
	if code, _ := codeOf(t, err); code != "k05.unavailable.not_built" {
		t.Errorf("a refused stream gives %q", code)
	}
}

func TestAStreamCanEndWithAProblemOfTheProvider(t *testing.T) {
	for text, want := range map[string]struct{ code, origin string }{
		`{"code":"k09.forbidden.denied","class":"forbidden","status":403}`: {
			"k05.forbidden.denied", "k09.forbidden.denied",
		},
		`{"code":"k09.unavailable.not_built","class":"unavailable","status":501}`: {
			"k05.unavailable.not_built", "k09.unavailable.not_built",
		},
		`{"code":"nonsense"}`: {"k05.internal.bad_response", ""},
	} {
		calls := played(t, stream("event: note\ndata: {\"text\":\"a\"}\n\nevent: error\ndata: "+text+"\n\n", true))
		notes := 0
		err := calls.Watch(servicetest.Run(t), "watch", client.Input{}, time.Minute, func(name string, _ []byte) error {
			if name != "note" {
				return errors.New("the error was handed on as an event")
			}
			notes++
			return nil
		})
		code, own := codeOf(t, err)
		origin := ""
		if own.Origin != nil {
			origin = own.Origin.Code
		}
		if code != want.code || origin != want.origin || notes != 1 {
			t.Errorf("%s gives %q with origin %q after %d notes", text, code, origin, notes)
		}
	}
}

// A form of the contract's own can have the problem as well. Then the way to the origin goes on, but what the
// provider has answered is still its form.
func TestAFormOfItsOwnCanNameTheOrigin(t *testing.T) {
	origin := problem.Shared("k13").New("halted.provider", problem.WithProvider("k18"))
	received := problem.Shared("k09").New("halted.evidence", problem.Via("k13", "append", origin))
	for name, test := range map[string]struct {
		problem any
		origin  string
	}{
		"a problem":      {received, "k13.halted.provider"},
		"something else": {"halted", ""},
		"no code":        {map[string]string{"title": "Halted"}, ""},
	} {
		calls := played(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.MarshalWrite(w, map[string]any{"text": "temporarily_unavailable", "problem": test.problem})
		})
		_, err := calls.Call(servicetest.Run(t), "grant", client.Input{}, nil)
		code, own := codeOf(t, err)
		if code != "k05.unavailable.provider" {
			t.Fatalf("%s: %v", name, err)
		}
		if found := own.Origin != nil; found != (test.origin != "") || found && own.Origin.Code != test.origin {
			t.Errorf("%s: the origin is %+v", name, own.Origin)
		}
		if _, answered := client.Received(err); answered {
			t.Errorf("%s: the form counts as a problem of the provider", name)
		}
		if test.origin != "" && !strings.Contains(err.Error(), "k09.halted.evidence") {
			t.Errorf("the log says only %q", err)
		}
	}
}

func TestErrorsInAFormOfTheContractsOwn(t *testing.T) {
	for status, own := range map[int]string{
		http.StatusBadRequest:         "k05.internal.unexpected",
		http.StatusServiceUnavailable: "k05.unavailable.provider",
		http.StatusForbidden:          "k05.internal.bad_response",
	} {
		calls := played(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"text":"invalid_grant"}`)
		})
		output, err := calls.Call(servicetest.Run(t), "grant", client.Input{}, nil)
		if code, _ := codeOf(t, err); code != own || output != nil {
			t.Errorf("status %d gives %q", status, code)
		}
		var declared *client.Declared
		if inContract := status != http.StatusForbidden; errors.As(err, &declared) != inContract {
			t.Errorf("status %d: declared answer %v", status, declared)
		} else if inContract && (declared.Status != status || string(declared.Body) != `{"text":"invalid_grant"}`) {
			t.Errorf("status %d: declared answer %+v", status, declared)
		}
	}
}
