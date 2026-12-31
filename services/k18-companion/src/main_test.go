// Tests of the running companion: a program in the test process, units that call it over real
// connections, the stand-in of K13, and a database in a container.

package main

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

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
	calls := kernel.Client("k18-installer", client.Provider{
		Workload: "k09-search", Address: started.Address(), Contract: unit.HealthContract,
	}, nil)
	says := func() (said unit.State) {
		t.Helper()
		if _, err := calls.Call(servicetest.Run(t), "getUnitHealth", client.Input{}, &said); err != nil {
			t.Fatal(err)
		}
		return said
	}
	if state := says(); !state.Ready {
		t.Errorf("with its program the companion says %+v", state)
	}
	running.Close()
	// The program is no component of the installation, so the companion names nobody it waits for.
	if state := says(); state.Ready || state.WaitsFor != nil {
		t.Errorf("without its program the companion says %+v", state)
	}
	if report := started.Report(); report.Ready || !strings.HasPrefix(report.Reasons[0], "program: ") {
		t.Errorf("without its program the health report has the reasons %v", report.Reasons)
	}
}

func TestAProgramCallsAnotherThroughBothCompanions(t *testing.T) {
	kernel := trusttest.New(t)
	other := settingsOf(program(t))
	other["PROGRAM_CALLERS"] = "k09-search"
	settings := settingsOf(program(t))
	settings["PROGRAM_REACHES"], settings["PROGRAM_OUTBOUND_LISTEN"] = "k09-originals", "127.0.0.1:0"
	settings["K09_ORIGINALS_ADDRESS"] = kernel.Start(component("k09-originals"), other).Address()
	started := kernel.Start(component("k09-search"), settings)
	started.Address()
	address := "http://" + started.Log.Attribute(t, "the program can call others", "address")
	for path, want := range map[string]int{"/k09-originals/bucket": http.StatusOK, "/k13/": http.StatusForbidden} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != want {
			t.Errorf("%s gave the program status %d, not %d", path, response.StatusCode, want)
		}
		_ = response.Body.Close()
	}
	if entry := kernel.Chain.Only(t, "system.refused"); entry.Source != "k09-search" {
		t.Errorf("the refusal was recorded by %q", entry.Source)
	}
}

func TestNobodyElseGetsTheCertificateOfAProgram(t *testing.T) {
	kernel, settings := trusttest.New(t), settingsOf(program(t))
	settings["PROGRAM_REACHES"], settings["K09_ORIGINALS_ADDRESS"] = "k09-originals", "https://k09-originals:8443"
	if err := kernel.Start(component("k09-search"), settings).Wait(); err == nil {
		t.Error("the companion starts without a place for the calls of its program")
	}
	settings["PROGRAM_OUTBOUND_LISTEN"] = "0.0.0.0:0"
	if err := kernel.Start(component("k09-search"), settings).Wait(); !errors.Is(err, errOpenToAll) {
		t.Errorf("a listener for everyone gives %v", err)
	}
	settings = settingsOf(program(t))
	settings["DATABASE_ADDRESS"], settings["PROGRAM_DATABASE_LISTEN"] = "k18-database:5432", "0.0.0.0:0"
	if err := kernel.Start(component("k09-search"), settings).Wait(); !errors.Is(err, errOpenToAll) {
		t.Errorf("a database for everyone gives %v", err)
	}
}

func TestAProgramFindsItsDatabaseAtItsCompanion(t *testing.T) {
	kernel, settings := trusttest.New(t), settingsOf(program(t))
	maps.Copy(settings, storetest.Settings(t, kernel.Installation))
	settings["PROGRAM_DATABASE_LISTEN"] = "127.0.0.1:0"
	started := kernel.Start(component("k09-search"), settings)
	started.Address()
	address := started.Log.Attribute(t, "the program has a database", "address")
	connection, err := pgx.Connect(t.Context(), "postgres://anybody@"+address+"/index?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close(context.WithoutCancel(t.Context())) }()
	if _, err := connection.Exec(t.Context(), "CREATE TABLE document (id integer PRIMARY KEY)"); err != nil {
		t.Errorf("the program cannot use its database: %v", err)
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
