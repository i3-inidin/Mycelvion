// What surrounds the unit in its tests: its database and its settings, and those who read checkpoints.

package main

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/api"
)

const (
	// patience bounds how long a test waits for the unit to notice something.
	patience = 60 * time.Second
	// nobody is an address where nobody answers.
	nobody = "127.0.0.1:1"
)

// stage is a unit with a database that it keeps over a restart, and the acceptor whose tree it signs.
type stage struct {
	*trusttest.Unit

	t        *testing.T
	kernel   *trusttest.Kernel
	k13      *chain
	settings map[string]string
	// document is the configuration.
	document map[string]any
}

// prepare returns a unit that has not started yet, beside a tree with three entries.
func prepare(t *testing.T) *stage {
	t.Helper()
	kernel, k13 := trusttest.New(t), newChain()
	k13.grow(3)
	settings := storetest.Settings(t, kernel.Installation)
	settings["EVENTS_ADDRESS"] = nobody // checkpoints are signed without the event transport
	settings["K13_ADDRESS"] = kernel.Serve("k13", server.Settings{
		Catalogue: servicetest.Catalogue(t, "k13"), Verifier: kernel.Issuer.Verifier("k13"),
		Provided: []server.Provided{{Contract: evidence.Contract, Handlers: k13.handlers()}},
	})
	made := &stage{t: t, kernel: kernel, k13: k13, settings: settings, document: map[string]any{}}
	made.configure(nil) // without time stamps
	return made
}

// run starts the unit and waits until it is ready.
func (s *stage) run() {
	s.t.Helper()
	s.Unit = s.kernel.Start(component(), s.settings)
	s.Address()
}

// end stops the unit.
func (s *stage) end() {
	s.t.Helper()
	if err := s.Stop(); err != nil {
		s.t.Fatalf("the unit ended with %v", err)
	}
}

// ask calls the unit as a component.
func (s *stage) ask(caller, operation string, input client.Input, answer any) error {
	s.t.Helper()
	calls := s.kernel.Client(caller, client.Provider{
		Workload: workload, Address: s.Address(), Contract: api.Checkpoints,
		Failure: "unavailable.provider", Timeout: 10 * time.Second,
	}, nil)
	_, err := calls.Call(servicetest.Run(s.t), operation, input, answer)
	return err
}

// signed is Checkpoint in the contract.
type signed struct {
	Note    string         `json:"note"`
	Epoch   uint64         `json:"epoch"`
	Size    uint64         `json:"size"`
	Root    wire.Hash      `json:"root"`
	Created wire.Timestamp `json:"created"`

	Token     []byte `json:"timestamp_token"`
	Provider  string `json:"timestamp_provider"`
	Witnessed uint64 `json:"witnessed_by"`
}

// latest reads the last checkpoint. Its size is zero if there is none.
func (s *stage) latest() (last signed) {
	s.t.Helper()
	if _, text := s.read("latest"); json.Unmarshal(text, &last) != nil {
		s.t.Fatalf("the answer is %.300s", text)
	}
	return last
}

// read reads a checkpoint as anybody can: without a certificate and without saying why.
func (s *stage) read(which string) (status int, text []byte) {
	s.t.Helper()
	transport := s.kernel.Identity("k15").Transport(workload)
	transport.TLSClientConfig.GetClientCertificate = nil
	defer transport.CloseIdleConnections()
	anybody := http.Client{Transport: transport, Timeout: 10 * time.Second}
	response, err := anybody.Get(s.Address() + "/v1/checkpoints/" + which)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if text, err = io.ReadAll(response.Body); err != nil {
		s.t.Fatal(err)
	}
	return response.StatusCode, text
}

// waitFor waits until the last checkpoint is that of a size in the current epoch, and returns what it says.
func (s *stage) waitFor(size uint64) checkpoint.Checkpoint {
	s.t.Helper()
	var last signed
	until(s.t, fmt.Sprintf("%d/%d", s.k13.now(), size), func() string {
		last = s.latest()
		return fmt.Sprintf("%d/%d", last.Epoch, last.Size)
	})
	return s.open(last)
}

// open returns what a checkpoint says after a check of its signatures with the keys that K18 publishes.
func (s *stage) open(shown signed) checkpoint.Checkpoint {
	s.t.Helper()
	vault := s.kernel.Client("k15", keys.Provider(s.kernel.Vault.Address), nil)
	published, err := keys.NewService(vault, servicetest.Catalogue(s.t, "k15")).
		KeySet(servicetest.Run(s.t), "k13.checkpoint")
	if err != nil {
		s.t.Fatal(err)
	}
	classical, _ := published.Active(jose.EdDSA)
	postQuantum, _ := published.Active(jose.MLDSA65)
	origin := checkpoint.Origin("test", shown.Epoch)
	said, err := checkpoint.Open([]byte(shown.Note), origin, classical, postQuantum)
	if err != nil || said.Size != shown.Size || said.Root != shown.Root || shown.Created.IsZero() {
		s.t.Fatalf("the note says %+v, %v; the answer was %+v", said, err, shown)
	}
	return said
}

// becomes waits until the unit says how the signing goes, and about which tree its last checkpoint is.
func (s *stage) becomes(signing string, size uint64) {
	s.t.Helper()
	until(s.t, fmt.Sprintf("%s %d", signing, size), func() string {
		var health struct {
			Signing string         `json:"signing"`
			Last    wire.Timestamp `json:"last_checkpoint"`
			Epoch   uint64         `json:"epoch"`
			Size    uint64         `json:"size"`
		}
		if err := s.ask("k14", "health", client.Input{}, &health); err != nil {
			return err.Error()
		}
		if known := health.Size > 0; known != (health.Epoch > 0) || known == health.Last.IsZero() {
			s.t.Fatalf("health %+v", health)
		}
		return fmt.Sprintf("%s %d", health.Signing, health.Size)
	})
}

// codeOf returns the code of a refusal, or the text of another error.
func codeOf(err error) string {
	if received, answered := client.Received(err); answered {
		return received.Code
	}
	if err == nil {
		return "no error"
	}
	return err.Error()
}

// until repeats an attempt until it returns a text or the test has waited too long.
func until(t *testing.T, wanted string, attempt func() string) {
	t.Helper()
	var last string
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if last = attempt(); last == wanted {
			return
		}
	}
	t.Fatalf("still %q, not %q", last, wanted)
}
