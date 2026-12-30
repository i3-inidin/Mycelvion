// Package knowledgetest gives the tests of the knowledge layer the programs that are not ours, each in a
// container behind a companion as in a real installation. Docker must be on the machine; without it the
// tests fail. Nothing here runs outside of tests.
package knowledgetest

import (
	"fmt"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
)

// startWait bounds how long a program may take until it answers.
const startWait = 2 * time.Minute

// asking asks a program whether it works.
var asking = &http.Client{Timeout: 5 * time.Second}

// running is a program in its container. It works when the path answers without a server error.
type running struct {
	*containertest.Container
	path string
}

// The programs of a test process, by the names of their certificates; each runs once.
var (
	starting sync.Mutex
	programs = map[string]*running{}
)

// Main runs the tests of a package, and removes the database and the programs afterwards:
//
//	func TestMain(m *testing.M) { os.Exit(knowledgetest.Main(m)) }
func Main(m *testing.M) int {
	code := storetest.Main(m)
	for name, program := range programs {
		if err := program.Remove(); err != nil {
			fmt.Fprintln(os.Stderr, name, "is left:", err)
			code = 1
		}
	}
	return code
}

// Outage runs a function while a program is stopped. Tests that use it do not run in parallel.
func Outage(t *testing.T, name string, during func()) {
	t.Helper()
	program := programs[name]
	if err := program.Stop(); err != nil {
		t.Fatal(err)
	}
	// The other tests need the program also when the function ends this one.
	defer func() {
		if err := program.Continue(); err != nil {
			t.Fatal(err)
		}
		program.await(t, name)
	}()
	during()
}

// confined returns the options of a container that has no more rights than a program of an installation
// (K18 LLD 5.1): a user of its own, no privileges, and nothing it can write to but what is named.
func confined(user string, more ...string) []string {
	return append([]string{
		"--user", user, "--read-only", "--tmpfs", "/tmp", "--cap-drop", "ALL",
		"--security-opt", "no-new-privileges:true",
	}, more...)
}

// launch starts a program with the first test that needs it.
func launch(t *testing.T, name, path string, wanted containertest.Program) *running {
	t.Helper()
	starting.Lock()
	defer starting.Unlock()
	if started, runs := programs[name]; runs {
		return started
	}
	container, err := containertest.Run(wanted)
	if err != nil {
		t.Fatal(err)
	}
	started := &running{container, path}
	programs[name] = started
	started.await(t, name)
	return started
}

// await waits until the program works.
func (r *running) await(t *testing.T, name string) {
	t.Helper()
	last := ""
	for end := time.Now().Add(startWait); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		response, err := asking.Get("http://" + r.Address + r.path) //nolint:gosec // own container
		if err != nil {
			last = err.Error()
			continue
		}
		_ = response.Body.Close()
		if last = response.Status; response.StatusCode < http.StatusInternalServerError {
			return
		}
	}
	t.Fatalf("%s does not answer: %s\n%s", name, last, r.Log())
}
