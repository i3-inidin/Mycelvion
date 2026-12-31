// Tests of the way out: a program calls workloads of the installation through its companion.

package companion_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/companion"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

// exit is the companion of k15-collector as the program sees it. The program may call k15-metrics, and
// k15-logs, whose address leads to somebody else.
type exit struct {
	t       *testing.T
	chain   *chain
	log     *servicetest.Log
	address string
}

// open starts the companion; provider answers as k15-metrics.
func open(t *testing.T, provider http.HandlerFunc) *exit {
	t.Helper()
	installation := servicetest.New(t)
	address := func(workload string, handler http.Handler) *url.URL {
		parsed, err := url.Parse(installation.Listen(workload, true, handler))
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	made := &exit{t: t, chain: &chain{}, log: servicetest.NewLog()}
	front, err := companion.New(companion.Settings{
		Workload: "k15-collector", Target: &url.URL{Scheme: "http", Host: "127.0.0.1:1"}, Callers: []string{"k05"},
		Reaches: map[string]*url.URL{
			"k15-metrics": address("k15-metrics", provider),
			"k15-logs":    address("k15-traces", http.NotFoundHandler()),
		},
		Connect: installation.Identity("k15-collector").Transport, Catalogue: servicetest.Catalogue(t, "k15"),
		Recorder: made.chain, Log: slog.New(made.log), BodyLimit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	made.address = "http://" + listener.Addr().String()
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- server.ListenPlain(ctx, listener, front.Outbound(), slog.New(made.log)) }()
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Errorf("the way out ended with %v", err)
		}
	})
	return made
}

// ask sends a request as the program and returns status and text, or the problem of the companion.
func (e *exit) ask(path, body string) (int, string, *problem.Problem) {
	e.t.Helper()
	request, err := http.NewRequestWithContext(e.t.Context(), http.MethodPost, e.address+path, strings.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	request.Header.Set(callctx.HeaderPurpose, "answer")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.Header.Get("Content-Type") == problem.ContentType {
		refused, err := problem.Read(response)
		if err != nil {
			e.t.Fatal(err)
		}
		return response.StatusCode, "", refused
	}
	text, err := io.ReadAll(response.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return response.StatusCode, string(text), nil
}

func TestAProgramCallsWhomItsDescriptionNames(t *testing.T) {
	asked := make(chan string, 1)
	made := open(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		peer, _ := identity.Peer(r.TLS)
		call, err := callctx.Read(r.Header)
		if err != nil || call.Deadline.IsZero() {
			t.Errorf("the context of the call: %+v, %v", call, err)
		}
		asked <- strings.Join([]string{peer.Component, call.Purpose, r.Method, r.URL.String(), string(body)}, " ")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "taken")
	})
	status, text, refused := made.ask("/k15-metrics/api/v1/write?a=%2Fb", "numbers")
	if refused != nil || status != http.StatusAccepted || text != "taken" {
		t.Fatalf("the program got %d %q (%v)", status, text, refused)
	}
	want := "k15-collector system.program-call POST /api/v1/write?a=%2Fb numbers"
	if got := <-asked; got != want {
		t.Errorf("k15-metrics was asked %q, want %q", got, want)
	}
}

func TestAProgramCallsNobodyElse(t *testing.T) {
	made := open(t, func(http.ResponseWriter, *http.Request) { t.Error("k15-metrics was asked") })
	for _, path := range []string{"/k13/v1/entries", "/k15-metric/", "/", "/what%20somebody%20asked/k15-metrics"} {
		if status, _, refused := made.ask(path, ""); refused == nil || status != http.StatusForbidden ||
			refused.Code != "k15.forbidden.edge" || refused.Evidence == nil {
			t.Errorf("%s: the program got %d %+v", path, status, refused)
		}
	}
	want := server.Refusal{Operation: "companion.outbound", Caller: "k15-collector", Code: "k15.forbidden.edge"}
	if len(made.chain.refusals) != 4 || slices.ContainsFunc(made.chain.refusals, func(each server.Refusal) bool {
		return each != want
	}) {
		t.Errorf("recorded %+v", made.chain.refusals)
	}
}

func TestACallThatFailsSaysSo(t *testing.T) {
	made := open(t, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	for path, code := range map[string]string{
		// The address of k15-logs leads to a workload with another name.
		"/k15-logs/otlp": "k15.unavailable.provider", "/k15-metrics/": "k15.unavailable.provider",
	} {
		if _, _, refused := made.ask(path, ""); refused == nil || refused.Code != code {
			t.Errorf("%s: the program got %+v, not %s", path, refused, code)
		}
	}
	if _, _, refused := made.ask("/k15-metrics/", "more than ten"); refused == nil ||
		refused.Code != "k15.invalid.request" {
		t.Errorf("a large call got %+v", refused)
	}
	if code := made.log.Attribute(t, "request not passed on", "code"); code != "k15.unavailable.provider" {
		t.Errorf("the log says %q", code)
	}
}
