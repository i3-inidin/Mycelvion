package guardians_test

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/adapters/guardians"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/api"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/domain/actions"
)

const (
	guide = `{"tool": {"id": "erp-payments", "versions": ["3.2.0"]}, "credential_header": "Authorization",
		"routes": [{
			"action": "file.write", "method": "POST", "path": "/folders/{$target}/files", "place": "location"
		}]}`
	used = "0194b0a0-0000-7000-8000-000000000001"

	unreachable = "k11.unavailable.target"
	notBuilt    = "k11.unavailable.not_built"
)

// said is an answer in the name of a guardian.
type said struct {
	verdict, media, body string
	status               int
}

// stop is the answer of a guardian that has sent nothing. The code has its class in the middle.
func stop(status int, code string) said {
	_, rest, _ := strings.Cut(code, ".")
	class, reason, _ := strings.Cut(rest, ".")
	body := `{"type": "urn:mycelvion:problem:` + class + `", "title": "Stopped", "status": ` +
		strconv.Itoa(status) + `, "code": "` + code + `", "class": "` + class + `", "retryable": false,
		"run": "` + used + `", "reason": "` + reason + `", "token": "` + used + `"}`
	return said{"stopped", problem.ContentType, body, status}
}

// play starts a guardian and returns the way to it, the connection, and the number of requests it has got.
func play(
	t *testing.T, name string, handler http.HandlerFunc,
) (*guardians.Guardians, actions.Connection, *atomic.Int32) {
	t.Helper()
	installation, requests := servicetest.New(t), &atomic.Int32{}
	address := installation.Listen(name, true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		handler(w, r)
	}))
	way := guardians.New(installation.Identity("k11-adapter-rest"), api.Catalogue)
	return way, actions.Connection{Tool: "erp-payments", Version: "3.2.0", Endpoint: address, Guardian: "k20"}, requests
}

// saying returns a handler that always gives the same answer.
func saying(answer said) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if answer.verdict != "" {
			w.Header().Set("Mycelvion-Guardian", answer.verdict)
		}
		w.Header().Set("Content-Type", answer.media)
		w.WriteHeader(answer.status)
		_, _ = io.WriteString(w, answer.body)
	}
}

// hesitate takes a request and does not answer before the sender has left.
func hesitate(_ http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	<-r.Context().Done()
}

// breakOff ends the connection without an answer.
func breakOff(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

// garble answers with something that is no HTTP.
func garble(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	connection, _, err := http.NewResponseController(w).Hijack()
	if err != nil {
		panic(err)
	}
	_, _ = io.WriteString(connection, "HTTP/1.1 ada\r\n\r\n")
	_ = connection.Close()
}

// request returns a request for the tool.
func request() actions.Request {
	return actions.Request{
		Method: http.MethodPost, Path: "/folders/a%20b/files", Body: []byte(`{"name":"minutes.txt"}`),
		Header: http.Header{"Idempotency-Key": {"plan/3"}},
	}
}

func TestTheGuardianSaysWhichRequestsItTakes(t *testing.T) {
	way, connection, requests := play(t, "k20", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/" ||
			r.Header.Get("Mycelvion-Run") == "" || r.ProtoMajor != 1 {
			t.Errorf("asked with %s %s, %v", r.Method, r.URL, r.Header)
		}
		saying(said{"routes", "application/json", guide, http.StatusOK})(w, r)
	})
	routes, err := way.Routes(servicetest.Run(t), connection)
	if err != nil || requests.Load() != 1 {
		t.Fatalf("%v after %d requests", err, requests.Load())
	}
	if routes.Tool.ID != "erp-payments" || len(routes.Routes) != 1 || routes.Routes[0].Place != "location" {
		t.Errorf("read %+v", routes)
	}
}

func TestWithoutRoutesNothingIsKnown(t *testing.T) {
	for name, each := range map[string]struct {
		answer said
		wanted string
	}{
		"a halt":                     {stop(503, "k20.halted.halt"), "k11.halted.provider"},
		"another sender":             {stop(403, "k20.forbidden.edge"), unreachable},
		"an answer of somebody else": {said{"", "application/json", guide, 200}, unreachable},
		"an answer of the tool":      {said{"forwarded", "application/json", guide, 200}, unreachable},
		"no routes":                  {said{"routes", "application/json", `{"routes": []}`, 200}, unreachable},
		"half an answer":             {said{"routes", "application/json", guide[:40], 200}, unreachable},
	} {
		way, connection, _ := play(t, "k20", saying(each.answer))
		_, err := way.Routes(servicetest.Run(t), connection)
		if failure, is := problem.As(err); !is || failure.Code != each.wanted {
			t.Errorf("%s: %v instead of %s", name, err, each.wanted)
		}
	}
}

func TestARequestArrivesAsItIs(t *testing.T) {
	way, connection, _ := play(t, "k20", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost || r.RequestURI != "/folders/a%20b/files" ||
			string(body) != `{"name":"minutes.txt"}` || r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("Idempotency-Key") != "plan/3" || r.Header.Get("Mycelvion-Purpose") == "" ||
			r.Header.Get("Mycelvion-Deadline") == "" {
			t.Errorf("got %s %s %s, %v, %v", r.Method, r.RequestURI, body, r.Header, err)
		}
		saying(said{"forwarded", "text/plain", "whatever the tool says", http.StatusCreated})(w, r)
	})
	ctx, cancel := context.WithTimeout(servicetest.Run(t), time.Minute)
	defer cancel()
	answer, err := way.Send(ctx, connection, request())
	if err != nil || answer.Kind != actions.Forwarded || answer.Status != http.StatusCreated {
		t.Errorf("%+v, %v", answer, err)
	}
}

// Once there was a connection, only the guardian itself can say what became of a request. It is sent once,
// whatever happens.
func TestARequestIsSentOnce(t *testing.T) {
	stopped := stop(403, "k20.forbidden.limit")
	silent := said{"unanswered", problem.ContentType, stopped.body, http.StatusBadGateway}
	otherwise := stopped
	otherwise.status = http.StatusBadGateway
	for name, each := range map[string]struct {
		handler http.HandlerFunc
		wanted  actions.Kind
	}{
		"stopped":                    {saying(stopped), actions.Stopped},
		"a redirection":              {saying(said{"forwarded", "text/plain", "", 307}), actions.Forwarded},
		"unanswered":                 {saying(silent), actions.Lost},
		"an answer of somebody else": {saying(said{"", "text/plain", "", 201}), actions.Lost},
		"the answer to a question":   {saying(said{"routes", "application/json", guide, 200}), actions.Lost},
		"stopped without a reason":   {saying(said{"stopped", problem.ContentType, "{}", 403}), actions.Lost},
		"stopped in two ways":        {saying(otherwise), actions.Lost},
		"a lost connection":          {breakOff, actions.Lost},
		"a late answer":              {hesitate, actions.Lost},
		"no form of an answer":       {garble, actions.Lost},
	} {
		t.Run(name, func(t *testing.T) {
			way, connection, requests := play(t, "k20", each.handler)
			ctx, cancel := context.WithTimeout(servicetest.Run(t), 2*time.Second)
			defer cancel()
			answer, err := way.Send(ctx, connection, request())
			if err != nil || answer.Kind != each.wanted || requests.Load() != 1 {
				t.Errorf("%+v, %v after %d requests", answer, err, requests.Load())
			}
			isLimit := answer.Token == used && answer.Problem != nil && answer.Problem.Code == "k20.forbidden.limit"
			if isLimit != (answer.Kind == actions.Stopped) {
				t.Errorf("stopped with %+v", answer)
			}
			if answer.Kind == actions.Lost && answer.Cause == nil {
				t.Error("nobody learns why")
			}
		})
	}
}

// net/http would repeat a request with an Idempotency-Key when the server closes a connection that was used before.
func TestAnEarlierRequestDoesNotCauseASecondOne(t *testing.T) {
	var before atomic.Bool
	way, connection, requests := play(t, "k20", func(w http.ResponseWriter, r *http.Request) {
		if before.Swap(true) {
			breakOff(w, r)
		}
		saying(said{"forwarded", "text/plain", "", http.StatusCreated})(w, r)
	})
	for i, wanted := range []actions.Kind{actions.Forwarded, actions.Lost} {
		answer, err := way.Send(servicetest.Run(t), connection, request())
		if err != nil || answer.Kind != wanted || int(requests.Load()) != i+1 {
			t.Fatalf("request %d: %+v, %v after %d requests", i+1, answer, err, requests.Load())
		}
	}
}

// The path of a request can hold parameters, and an answer anything, so no error may quote them.
func TestNoErrorHasContent(t *testing.T) {
	way, connection, _ := play(t, "k20", garble)
	sent := request()
	sent.Path = "/mailboxes/ada%40example.org/files"
	answer, err := way.Send(servicetest.Run(t), connection, sent)
	if err != nil || answer.Cause == nil || strings.Contains(answer.Cause.Error(), "ada") {
		t.Errorf("a lost answer: %v, %v", answer.Cause, err)
	}
	broken := sent
	broken.Path = "/mailboxes/ada%zz"
	for endpoint, each := range map[string]actions.Request{"https://127.0.0.1:1": sent, connection.Endpoint: broken} {
		connection.Endpoint = endpoint
		_, err := way.Send(servicetest.Run(t), connection, each)
		if err == nil || strings.Contains(err.Error(), "ada") {
			t.Errorf("%s: %v", endpoint, err)
		}
	}
}

// Without a connection to the right guardian nothing has left the unit.
func TestWithoutAConnectionNothingIsSent(t *testing.T) {
	way, reachable, requests := play(t, "k20-web", saying(said{"forwarded", "text/plain", "", 201}))
	for name, each := range map[string]struct {
		change func(connection *actions.Connection)
		wanted string
	}{
		"another guardian": {func(*actions.Connection) {}, unreachable},
		"nobody there":     {func(c *actions.Connection) { c.Endpoint = "https://127.0.0.1:1" }, unreachable},
		"no guardian":      {func(c *actions.Connection) { c.Guardian = "" }, notBuilt},
		"a path":           {func(c *actions.Connection) { c.Endpoint += "/tool" }, notBuilt},
		"another protocol": {func(c *actions.Connection) { c.Endpoint = "smtp://k20:465" }, notBuilt},
	} {
		connection := reachable
		each.change(&connection)
		answer, err := way.Send(servicetest.Run(t), connection, request())
		if failure, is := problem.As(err); !is || failure.Code != each.wanted || requests.Load() != 0 {
			t.Errorf("%s: %+v, %v after %d requests", name, answer, err, requests.Load())
		}
	}
}
