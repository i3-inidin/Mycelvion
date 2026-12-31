// Tests of the companion with a program in the test process and real connections.

package companion_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/companion"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const testHash = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// chain records refusals, or fails.
type chain struct {
	mu       sync.Mutex
	refusals []server.Refusal
	failure  error
}

func (c *chain) Refused(_ context.Context, refusal server.Refusal) (wire.EvidenceRef, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refusals = append(c.refusals, refusal)
	return wire.EvidenceRef{Sequence: 7, Hash: testHash}, c.failure
}

// setup is a program with its companion, which k09-ingest may use.
type setup struct {
	t            *testing.T
	installation *servicetest.Installation
	program      *httptest.Server
	chain        *chain
	address      string
}

// start runs a program and its companion; change adapts the settings of the companion.
func start(t *testing.T, program http.HandlerFunc, change func(*companion.Settings)) *setup {
	t.Helper()
	made := &setup{
		t: t, installation: servicetest.New(t), program: httptest.NewServer(program), chain: &chain{},
	}
	t.Cleanup(made.program.Close)
	settings := made.settings()
	if change != nil {
		change(&settings)
	}
	front, err := companion.New(settings)
	if err != nil {
		t.Fatal(err)
	}
	made.address = made.installation.Listen("k09-search", true, front)
	return made
}

// settings returns the usual settings of the companion.
func (s *setup) settings() companion.Settings {
	target, err := url.Parse(s.program.URL)
	if err != nil {
		s.t.Fatal(err)
	}
	return companion.Settings{
		Workload: "k09-search", Target: target, Callers: []string{"k09-ingest"},
		Catalogue: servicetest.Catalogue(s.t, "k09"), Recorder: s.chain, Log: slog.New(slog.DiscardHandler),
	}
}

// ask sends a request as a workload and returns status and body, or the problem of the companion.
func (s *setup) ask(caller, path string, body io.Reader) (int, string, *problem.Problem) {
	s.t.Helper()
	request, err := http.NewRequestWithContext(s.t.Context(), http.MethodPut, s.address+path, body)
	if err != nil {
		s.t.Fatal(err)
	}
	request.Header.Set(companion.CallerHeader, "k13")
	transport := s.installation.Identity(caller).Transport("k09-search")
	defer transport.CloseIdleConnections()
	response, err := transport.RoundTrip(request)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.Header.Get("Content-Type") == problem.ContentType {
		refused, err := problem.Read(response)
		if err != nil {
			s.t.Fatal(err)
		}
		return response.StatusCode, "", refused
	}
	text, err := io.ReadAll(response.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return response.StatusCode, string(text), nil
}

func TestAProgramAnswersItsUsers(t *testing.T) {
	asked := make(chan string, 1)
	made := start(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked <- strings.Join([]string{
			r.Header.Get(companion.CallerHeader), r.Method, r.Host, r.URL.String(), string(body),
		}, " ")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "indexed")
	}, nil)
	status, text, refused := made.ask("k09-ingest", "/index/_doc?refresh=true", strings.NewReader("text"))
	if refused != nil || status != http.StatusCreated || text != "indexed" {
		t.Fatalf("the program answered %d %q (%v)", status, text, refused)
	}
	want := "k09-ingest PUT " + strings.TrimPrefix(made.address, "https://") + " /index/_doc?refresh=true text"
	if got := <-asked; got != want {
		t.Errorf("the program was asked %q, want %q", got, want)
	}
}

func TestAProgramCanAnswerSomePathsAtAnotherAddress(t *testing.T) {
	answer := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, name) }
	}
	other, third := httptest.NewServer(answer("intake")), httptest.NewServer(answer("traces"))
	defer other.Close()
	defer third.Close()
	made := start(t, answer("program"), func(settings *companion.Settings) {
		settings.Paths = map[string]*url.URL{
			"/v1":        {Scheme: "http", Host: strings.TrimPrefix(other.URL, "http://")},
			"/v1/traces": {Scheme: "http", Host: strings.TrimPrefix(third.URL, "http://")},
		}
	})
	for path, want := range map[string]string{
		"/": "program", "/api/v1/traces": "program", "/v1/logs": "intake", "/v1/traces?a=b": "traces",
	} {
		if _, text, refused := made.ask("k09-ingest", path, nil); text != want {
			t.Errorf("%s was answered by %q (%v), not by %s", path, text, refused, want)
		}
	}
}

func TestEveryoneElseIsRefusedAndRecorded(t *testing.T) {
	made := start(t, func(http.ResponseWriter, *http.Request) { t.Error("the program was asked") }, nil)
	_, _, refused := made.ask("k05", "/", nil)
	if refused == nil || refused.Code != "k09.forbidden.edge" || refused.Evidence == nil {
		t.Errorf("another component got %+v", refused)
	}
	want := []server.Refusal{{Operation: "companion", Caller: "k05", Code: "k09.forbidden.edge"}}
	if !slices.Equal(made.chain.refusals, want) {
		t.Errorf("recorded %+v", made.chain.refusals)
	}
	made.chain.failure = servicetest.Catalogue(t, "k09").New("halted.evidence")
	if _, _, refused := made.ask("k05", "/", nil); refused == nil || refused.Code != "k09.halted.evidence" {
		t.Errorf("without the evidence chain another component got %+v", refused)
	}
}

func TestAProgramHasLimits(t *testing.T) {
	entered, leave := make(chan struct{}, 1), make(chan struct{})
	made := start(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wait" {
			entered <- struct{}{}
			<-leave
		}
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			return
		}
		w.WriteHeader(http.StatusOK)
	}, func(settings *companion.Settings) { settings.InFlight, settings.BodyLimit = 1, 10 })
	known, unknown := strings.NewReader("more than ten"), io.MultiReader(strings.NewReader("more than ten"))
	for name, body := range map[string]io.Reader{"of a known size": known, "of an unknown size": unknown} {
		_, _, refused := made.ask("k09-ingest", "/", body)
		if refused == nil || refused.Code != "k09.invalid.request" {
			t.Errorf("a large request %s got %+v", name, refused)
		}
	}
	var group sync.WaitGroup
	group.Go(func() {
		if status, _, refused := made.ask("k09-ingest", "/wait", nil); status != http.StatusOK {
			t.Errorf("the first request got %d %+v", status, refused)
		}
	})
	<-entered
	_, _, refused := made.ask("k09-ingest", "/", nil)
	if refused == nil || refused.Code != "k09.unavailable.overloaded" {
		t.Errorf("a request too many got %+v", refused)
	}
	close(leave)
	group.Wait()
}

func TestAProgramThatDoesNotAnswerIsUnavailable(t *testing.T) {
	leave := make(chan struct{})
	made := start(t, func(http.ResponseWriter, *http.Request) { <-leave },
		func(settings *companion.Settings) { settings.Time = 100 * time.Millisecond })
	_, _, refused := made.ask("k09-ingest", "/", nil)
	if refused == nil || refused.Code != "k09.unavailable.provider" {
		t.Errorf("a program without an answer gives %+v", refused)
	}
	close(leave)
	made.program.Close()
	_, _, refused = made.ask("k09-ingest", "/", nil)
	if refused == nil || refused.Code != "k09.unavailable.provider" {
		t.Errorf("a program that is gone gives %+v", refused)
	}
}

func TestTheHealthOfAProgram(t *testing.T) {
	made := start(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/broken" {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}, nil)
	front, err := companion.New(made.settings())
	if err != nil {
		t.Fatal(err)
	}
	if err := front.Probe("/health")(); err != nil {
		t.Errorf("a program that works: %v", err)
	}
	if err := front.Probe("/broken")(); err == nil {
		t.Error("a program with an error looks healthy")
	}
	made.program.Close()
	if err := front.Probe("/health")(); err == nil {
		t.Error("a program that is gone looks healthy")
	}
}

func TestWrongSettingsEndTheStart(t *testing.T) {
	made := start(t, func(http.ResponseWriter, *http.Request) {}, nil)
	for name, change := range map[string]func(*companion.Settings){
		"no program": func(settings *companion.Settings) { settings.Target = nil },
		"a path":     func(settings *companion.Settings) { settings.Target.Path = "/admin" },
		"no callers": func(settings *companion.Settings) { settings.Callers = nil },
		"a path without an address": func(settings *companion.Settings) {
			settings.Paths = map[string]*url.URL{"/v1/traces": {Scheme: "http"}}
		},
		"calls without a certificate": func(settings *companion.Settings) {
			settings.Reaches = map[string]*url.URL{"k13": {Scheme: "https", Host: "k13:8443"}}
		},
		"calls without TLS": func(settings *companion.Settings) {
			settings.Reaches = map[string]*url.URL{"k13": {Scheme: "http", Host: "k13:8443"}}
			settings.Connect = made.installation.Identity("k09-search").Transport
		},
	} {
		settings := made.settings()
		change(&settings)
		if _, err := companion.New(settings); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestATestReachesAProgramThroughItsCompanion(t *testing.T) {
	made := start(t, func(http.ResponseWriter, *http.Request) {}, nil)
	program := strings.TrimPrefix(made.program.URL, "http://")
	made.address = made.installation.Program("k09-search", program, "k09-ingest")
	if status, _, refused := made.ask("k09-ingest", "/", nil); status != http.StatusOK || refused != nil {
		t.Errorf("a user got %d %v", status, refused)
	}
	if _, _, refused := made.ask("k05", "/", nil); refused == nil || refused.Code != "k09.forbidden.edge" {
		t.Errorf("another component got %+v", refused)
	}
}
