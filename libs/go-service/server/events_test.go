// Tests of streams: what the caller gets, and how a stream ends.

package server_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

// follow opens a stream as k05. The caller leaves when the context ends.
func (c *component) follow(ctx context.Context, path string) *bufio.Reader {
	c.t.Helper()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.address+path, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	callctx.NewCall("operations").Write(request.Header)
	response, err := (&http.Client{Transport: c.installation.Identity("k05").Transport("k09")}).Do(request)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { _ = response.Body.Close() })
	if response.StatusCode != http.StatusOK {
		c.t.Fatalf("the stream does not begin: status %d", response.StatusCode)
	}
	return bufio.NewReader(response.Body)
}

// streaming starts the test component with one stream.
func streaming(
	t *testing.T, id string, write func(events *server.Events) error, change func(*server.Settings),
) *component {
	t.Helper()
	return start(t, func(settings *server.Settings) {
		settings.Provided[0].Handlers[id] = func(context.Context, *server.Request) (*server.Answer, error) {
			return server.Stream(write), nil
		}
		if change != nil {
			change(settings)
		}
	})
}

func TestStreamSendsEventsUntilTheCallerLeaves(t *testing.T) {
	ended := make(chan struct{})
	running := streaming(t, "watchNotes", func(events *server.Events) error {
		defer close(ended)
		if events.Send("other", note{"first"}) == nil || events.Send("note", 7) == nil {
			return errors.New("an event outside the contract was sent")
		}
		if err := errors.Join(events.Send("note", note{"first"}), events.KeepAlive()); err != nil {
			return err
		}
		<-events.Context().Done()
		return errors.New("nobody is left to read")
	}, nil)
	ctx, leave := context.WithTimeout(t.Context(), 10*time.Second)
	defer leave()
	lines := running.follow(ctx, "/v1/changes")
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
	leave()
	<-ended
	if record := <-running.records; record.Code != "" {
		t.Errorf("a caller that left is recorded as %q", record.Code)
	}
}

// lastEvent reads a stream to its end and returns the problem in its event error, or nil.
func lastEvent(t *testing.T, lines *bufio.Reader) *problem.Problem {
	t.Helper()
	text, err := io.ReadAll(lines)
	if err != nil {
		t.Fatalf("the stream broke: %v", err)
	}
	_, message, found := strings.Cut(string(text), "event: error\ndata: ")
	if !found {
		return nil
	}
	received, err := problem.Decode([]byte(message))
	if err != nil {
		t.Fatalf("%v in %q", err, text)
	}
	return received
}

func TestAStreamThatFailsEndsWithItsProblem(t *testing.T) {
	for name, each := range map[string]struct {
		fail func() error
		code string
	}{
		"refusal": {
			func() error { return problem.Shared("k09").New("forbidden.denied") }, "k09.forbidden.denied",
		},
		"unknown error": {func() error { return errors.New("disk on fire") }, "k09.internal.unexpected"},
		"panic":         {func() error { panic("broken") }, "k09.internal.unexpected"},
		"no failure":    {func() error { return nil }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			kept := &recorder{}
			write := func(events *server.Events) error {
				return errors.Join(events.Send("note", note{"first"}), each.fail())
			}
			running := streaming(t, "readSlowly", write, func(settings *server.Settings) { settings.Recorder = kept })
			code := ""
			if received := lastEvent(t, running.follow(t.Context(), "/v1/slow")); received != nil {
				code = received.Code
				if received.Evidence == nil {
					t.Error("the problem refers to no entry of the evidence chain")
				}
			}
			record := <-running.records
			if code != each.code || record.Code != each.code || record.Status != http.StatusOK {
				t.Errorf("the caller gets %q, the record says %q with status %d", code, record.Code, record.Status)
			}
			if recorded := len(kept.refusals) == 1; recorded != (each.code != "") {
				t.Errorf("recorded %+v", kept.refusals)
			}
		})
	}
}

func TestAStreamWithoutNewsStaysAlive(t *testing.T) {
	write := func(events *server.Events) error {
		events.StayAlive(10 * time.Millisecond)
		for range 20 {
			if err := events.Send("note", note{"news"}); err != nil {
				return err
			}
			time.Sleep(15 * time.Millisecond)
		}
		return nil
	}
	text, err := io.ReadAll(streaming(t, "watchNotes", write, nil).follow(t.Context(), "/v1/changes"))
	if err != nil {
		t.Fatal(err)
	}
	rest := strings.ReplaceAll(string(text), "event: note\ndata: {\"text\":\"news\"}\n\n", "")
	if signs := strings.Count(rest, ": keep-alive\n\n"); signs < 3 || len(rest) != signs*len(": keep-alive\n\n") {
		t.Errorf("%d signs of life, and text between them: %q", signs, rest)
	}
}

func TestTheLastEventHasTheFormOfTheOperation(t *testing.T) {
	inner := problem.Shared("k13").New("halted.keys")
	write := func(*server.Events) error {
		return problem.Shared("k09").New("halted.evidence", problem.Via("k13", "writeEntry", inner))
	}
	reduced := func(failure *problem.Problem) *server.Answer {
		answer := server.JSON(failure.Status, problem.Problem{
			Type: failure.Type, Title: failure.Title, Status: failure.Status, Code: failure.Code,
		})
		answer.MediaType = problem.ContentType
		return answer
	}
	running := streaming(t, "readSlowly", write, func(settings *server.Settings) {
		settings.Provided[0].Forms = map[string]server.Form{"readSlowly": reduced}
	})
	received := lastEvent(t, running.follow(t.Context(), "/v1/slow"))
	if received == nil || received.Code != "k09.halted.evidence" || received.Origin != nil || received.Hops != nil {
		t.Errorf("the caller gets %+v", received)
	}
	if record := <-running.records; record.Origin != "k13.halted.keys" {
		t.Errorf("the record names the origin %q", record.Origin)
	}
}

func TestAStreamWithoutAnEventForItJustEnds(t *testing.T) {
	running := streaming(t, "watchNotes", func(*server.Events) error { return errors.New("disk on fire") }, nil)
	if received := lastEvent(t, running.follow(t.Context(), "/v1/changes")); received != nil {
		t.Errorf("an event outside the contract was sent: %v", received)
	}
	if record := <-running.records; record.Code != "k09.internal.unexpected" {
		t.Errorf("the record says %q", record.Code)
	}
}

// closing is a gate that a test closes.
type closing struct {
	catalogue *problem.Catalogue
	closed    atomic.Bool
}

func (c *closing) Check(callctx.Call) *problem.Problem {
	if c.closed.Load() {
		return c.catalogue.New("halted.halt")
	}
	return nil
}

func TestAHaltEndsRunningStreams(t *testing.T) {
	for name, each := range map[string]struct {
		duringHalt []string
		code       string
	}{
		"halted":                    {nil, "k09.halted.halt"},
		"allowed during a halt too": {[]string{"readSlowly"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			gate := &closing{catalogue: problem.Shared("k09")}
			write := func(events *server.Events) error {
				gate.closed.Store(true)
				select {
				case <-events.Context().Done():
					return events.Context().Err()
				case <-time.After(2500 * time.Millisecond):
					return nil
				}
			}
			running := streaming(t, "readSlowly", write, func(settings *server.Settings) {
				settings.Gate, settings.Provided[0].DuringHalt = gate, each.duringHalt
			})
			code := ""
			if received := lastEvent(t, running.follow(t.Context(), "/v1/slow")); received != nil {
				code = received.Code
			}
			if code != each.code {
				t.Errorf("the caller gets %q", code)
			}
		})
	}
}

func TestLongWorkEndsWhenTheGateCloses(t *testing.T) {
	gate := &closing{catalogue: problem.Shared("k09")}
	ctx, end := server.WhileOpen(t.Context(), gate, callctx.NewCall("operations"))
	defer end()
	gate.closed.Store(true)
	<-ctx.Done()
	if halt, halted := problem.As(context.Cause(ctx)); !halted || halt.Code != "k09.halted.halt" {
		t.Errorf("the work ends with %v", context.Cause(ctx))
	}
	free, done := server.WhileOpen(t.Context(), nil, callctx.NewCall("operations"))
	done()
	if cause := context.Cause(free); !errors.Is(cause, context.Canceled) {
		t.Errorf("work without a gate ends with %v", cause)
	}
}

// A handler that cannot undo its work takes the place of its stream first. When it returns no stream
// after all, the place is free again.
func TestAHandlerCanTakeThePlaceOfItsStream(t *testing.T) {
	var worked atomic.Int32
	end := make(chan struct{})
	running := start(t, func(settings *server.Settings) {
		settings.Streams = 1
		settings.Provided[0].Handlers["readSlowly"] = func(
			_ context.Context, request *server.Request,
		) (*server.Answer, error) {
			if err := errors.Join(request.TakeStream(), request.TakeStream()); err != nil {
				return nil, err
			}
			if worked.Add(1) == 1 {
				return nil, errors.New("disk on fire")
			}
			return server.Stream(func(events *server.Events) error {
				err := events.Send("note", note{"first"})
				<-end
				return err
			}), nil
		}
	})
	defer close(end)
	for index, expected := range []string{"k09.internal.unexpected", "", "k09.unavailable.overloaded"} {
		if _, code := running.call("k05", "GET", "/v1/slow", "", nil); code != expected {
			t.Errorf("request %d: %q", index+1, code)
		}
	}
	if worked.Load() != 2 {
		t.Errorf("the handler has worked %d times", worked.Load())
	}
}
