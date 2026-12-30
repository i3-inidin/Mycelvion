// Tests of the calls of gRPC through the companion.

package companion_test

import (
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/companion"
)

// calls runs a program that answers only HTTP/2 without a certificate, as a server of gRPC does, and
// returns its address.
func calls(t *testing.T, answer http.HandlerFunc) *url.URL {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	program := &http.Server{Handler: answer, ReadHeaderTimeout: time.Second, Protocols: new(http.Protocols)}
	program.Protocols.SetUnencryptedHTTP2(true)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = program.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = program.Close()
		<-ended
	})
	return &url.URL{Scheme: "http", Host: listener.Addr().String()}
}

// call sends a message to the companion as a client of gRPC does. It returns the status, the answer and the
// outcome, which comes after the answer, or with the headers when there is none.
func (s *setup) call(caller, method, message string) (status int, answer, outcome string) {
	s.t.Helper()
	request, err := http.NewRequestWithContext(s.t.Context(), http.MethodPost, s.address+method,
		io.MultiReader(strings.NewReader(message)))
	if err != nil {
		s.t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/grpc+proto")
	request.Header.Set("Te", "trailers")
	transport := s.installation.Identity(caller).Transport("k09-search")
	defer transport.CloseIdleConnections()
	response, err := transport.RoundTrip(request)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	text, err := io.ReadAll(response.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return response.StatusCode, string(text), response.Header.Get("Grpc-Status") + response.Trailer.Get("Grpc-Status")
}

func TestCallsOfGRPCKeepTheirOutcome(t *testing.T) {
	target := calls(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/grpc")
		if r.URL.Path == "/calendar.Service/Unknown" {
			// Without an answer the outcome takes the place of the headers.
			w.Header().Set("Grpc-Status", "12")
			return
		}
		question, _ := io.ReadAll(r.Body)
		_, _ = io.WriteString(w, r.Proto+" "+r.Header.Get("Te")+" "+string(question))
		// A server of gRPC does not announce what comes after its answer.
		w.Header().Set(http.TrailerPrefix+"Grpc-Status", "0")
	})
	made := start(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.Proto) },
		func(settings *companion.Settings) {
			settings.Paths = map[string]*url.URL{"/calendar.Service": target}
		})
	_, text, outcome := made.call("k09-ingest", "/calendar.Service/Find", "next monday")
	if text != "HTTP/2.0 trailers next monday" || outcome != "0" {
		t.Errorf("the program got and gave %q with the outcome %q", text, outcome)
	}
	if _, text, outcome := made.call("k09-ingest", "/calendar.Service/Unknown", ""); text != "" || outcome != "12" {
		t.Errorf("a call without an answer gave %q with the outcome %q", text, outcome)
	}
	if status, _, _ := made.call("k05", "/calendar.Service/Find", ""); status != http.StatusForbidden {
		t.Errorf("another component got status %d", status)
	}
	if _, text, refused := made.ask("k09-ingest", "/", nil); text != "HTTP/1.1" {
		t.Errorf("any other request came as %q (%v)", text, refused)
	}
}
