package containers

import (
	"strconv"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

// allowed returns how many connections the server of a stand is told to allow.
func allowed(t *testing.T, server service) int {
	t.Helper()
	for _, argument := range server.Command {
		if text, found := strings.CutPrefix(argument, "max_connections="); found {
			number, err := strconv.Atoi(text)
			if err != nil {
				t.Fatal(err)
			}
			return number
		}
	}
	t.Fatalf("the server is started with %q", server.Command)
	return 0
}

func TestTheServerAllowsWhatAllUnitsMayOpen(t *testing.T) {
	before := composed(t, func(*installation.Installation) {})
	needed, err := demand(before.Services)
	if err != nil {
		t.Fatal(err)
	}
	server := before.Services[databaseName]
	if limit := allowed(t, server); needed < 2*unitConnections || limit != needed+spare {
		t.Errorf("the units may open %d connections, the server allows %d", needed, limit)
	}
	after := composed(t, func(units *installation.Installation) {
		units.Units = append(units.Units,
			installation.Unit{Name: "k05-notes", Workload: "k05-notes", Keeper: "k05-notes", Instances: 3},
			installation.Unit{Name: "k05-cache", Workload: "k05-cache", Keeper: "k05-cache",
				Program: &installation.Program{Image: "x:1.0", User: "1000:1000", Port: 6000, Health: "/", Memory: 64}})
	})
	hasSettings(t, after.Services["k05-notes-2"], map[string]string{"MYCELVION_K05_DATABASE_CONNECTIONS": "10"})
	hasSettings(t, after.Services["k05-cache"], map[string]string{"MYCELVION_K05_DATABASE_CONNECTIONS": "50"})
	if _, opens := after.Services["k05-cache-program"].Environment["MYCELVION_K05_DATABASE_ADDRESS"]; opens {
		t.Error("the program finds the server without its companion")
	}
	larger := after.Services[databaseName]
	if more := allowed(t, larger) - allowed(t, server); more != 3*unitConnections+programConnections {
		t.Errorf("three instances and a program get %d connections more", more)
	}
	if larger.Memory == server.Memory || larger.Processes <= allowed(t, larger) {
		t.Errorf("the larger server has %s and %d processes", larger.Memory, larger.Processes)
	}
}

func TestAUnitWhoseConnectionsNobodyCountsIsAFault(t *testing.T) {
	services := map[string]service{"k05": {Environment: map[string]string{"MYCELVION_K05_DATABASE_ADDRESS": "x:5432"}}}
	if _, err := demand(services); err == nil || !strings.Contains(err.Error(), "k05") {
		t.Errorf("got %v", err)
	}
}

func TestAServerThatAllowsTooFewIsAFault(t *testing.T) {
	if err := enough(97, 97); err != nil {
		t.Error(err)
	}
	err := enough(280, 97)
	if err == nil {
		t.Fatal("a server for 97 connections is enough for 280")
	}
	for _, part := range []string{"280", "97", databaseName, "max_connections"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("%q does not name %s", err, part)
		}
	}
}
