// Tests of the running companion: a program in the test process, units that call it over real
// connections, and the stand-in of K13.

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// program is a program that is not ours.
func program(t *testing.T) *httptest.Server {
	t.Helper()
	running := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "found")
	}))
	t.Cleanup(running.Close)
	return running
}

// settingsOf returns the settings of the companion of a program.
func settingsOf(running *httptest.Server) map[string]string {
	return map[string]string{
		"PROGRAM_ADDRESS": strings.TrimPrefix(running.URL, "http://"),
		"PROGRAM_CALLERS": "k09,k09-ingest", "PROGRAM_HEALTH": "/health",
	}
}

// ask sends a request to the companion as a workload.
func ask(t *testing.T, kernel *trusttest.Kernel, caller, address string) *http.Response {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address+"/index/_search", nil)
	if err != nil {
		t.Fatal(err)
	}
	transport := kernel.Identity(caller).Transport("k09-search")
	t.Cleanup(transport.CloseIdleConnections)
	response, err := transport.RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	return response
}

func TestAProgramHasAPlaceInTheInstallation(t *testing.T) {
	kernel := trusttest.New(t)
	address := kernel.Start(component("k09-search"), settingsOf(program(t))).Address()
	for _, user := range []string{"k09", "k09-ingest"} {
		response := ask(t, kernel, user, address)
		if text, err := io.ReadAll(response.Body); err != nil || string(text) != "found" {
			t.Errorf("%s got %q, %v", user, text, err)
		}
	}
	refused, err := problem.Read(ask(t, kernel, "k05", address))
	if err != nil {
		t.Fatal(err)
	}
	entry := kernel.Chain.Only(t, "system.refused")
	if refused.Code != "k09.forbidden.edge" || refused.Evidence == nil || entry.Source != "k09-search" {
		t.Errorf("k05 got %+v, recorded by %q", refused, entry.Source)
	}
}

func TestACompanionIsReadyAsLongAsItsProgramWorks(t *testing.T) {
	kernel, running := trusttest.New(t), program(t)
	started := kernel.Start(component("k09-search"), settingsOf(running))
	started.Address()
	running.Close()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		report := started.Report()
		if !report.Ready && strings.HasPrefix(report.Reasons[0], "program: ") {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("without its program the companion says %+v", report)
		}
	}
}

func TestACompanionNeedsAProgramAndItsUsers(t *testing.T) {
	kernel := trusttest.New(t)
	if err := kernel.Start(component("k09-search"), nil).Wait(); err == nil {
		t.Error("the companion starts without a program")
	}
	if code := run(nil); code != 1 {
		t.Errorf("without a name the companion ends with %d", code)
	}
}
