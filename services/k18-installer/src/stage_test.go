// The installation of the tests: K22 and one unit, which people have written down for the check.

package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-identity/localca"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// once is what K22 of the tests takes one time for a certificate.
const once = "good for one time"

// works is what a unit says that can do its work.
var works = unit.State{Ready: true, Since: wire.Now()}

// stage is an installation with the files that a person gives the check.
type stage struct {
	*servicetest.Installation

	t *testing.T
	// units are the addresses in the file about the installation, by the name of the unit.
	units map[string][]string
	// key and credential are the paths of files.
	key, credential string
	// name is the one for which K22 takes the credential, database and events the addresses of the two servers.
	name, database, events string
	// execute carries out statements at the database server; servers sets it.
	execute func(statements ...string)
}

// newStage returns an installation in which everything answers as it has to.
func newStage(t *testing.T) *stage {
	t.Helper()
	made := &stage{Installation: servicetest.New(t), t: t, name: "k18-installer"}
	made.units = map[string][]string{
		"k22": {made.authority(made.Authority)}, "k05-assistant": {made.unit("k05-assistant", works)},
	}
	public, err := x509.MarshalPKIXPublicKey(made.Authority.BundleKey())
	if err != nil {
		t.Fatal(err)
	}
	made.key = made.file("bundle.pem", pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public}))
	made.credential = made.file("credential", []byte(once+"\n"))
	return made
}

// with gives the installation another K22, which takes the credential again, and k05-assistant other addresses.
func (s *stage) with(addresses ...string) *stage {
	s.t.Helper()
	s.units = map[string][]string{"k22": {s.authority(s.Authority)}, "k05-assistant": addresses}
	return s
}

// unit starts a unit that says how it is, and returns its address.
func (s *stage) unit(workload string, state unit.State) string {
	s.t.Helper()
	answer := func(context.Context, *server.Request) (*server.Answer, error) {
		return server.JSON(http.StatusOK, state), nil
	}
	return s.Serve(workload, server.Settings{
		Catalogue: servicetest.Catalogue(s.t, "k05"),
		Provided: []server.Provided{{
			Contract: unit.HealthContract, Handlers: server.Handlers{"getUnitHealth": answer},
		}},
	})
}

// stranger lets somebody with another identity answer, and returns the address.
func (s *stage) stranger(own *identity.Identity) string {
	s.t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		s.t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	log := slog.New(slog.DiscardHandler)
	go func() { ended <- server.Listen(ctx, listener, own.ServerTLS(true), http.NotFoundHandler(), log) }()
	s.t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			s.t.Error(err)
		}
	})
	return "https://" + listener.Addr().String()
}

// nobody returns an address at which nobody answers.
func (s *stage) nobody() string {
	s.t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		s.t.Fatal(err)
	}
	if err := listener.Close(); err != nil {
		s.t.Fatal(err)
	}
	return "https://" + listener.Addr().String()
}

// silent returns host and port at which somebody takes every connection and ends it without a word.
func (s *stage) silent() string {
	s.t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		s.t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			_ = connection.Close() // the other side sees the end either way
		}
	}()
	s.t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			s.t.Error(err)
		}
		<-ended
	})
	return listener.Addr().String()
}

// authority answers at the address of K22 with the certificates of an authority. It knows the operations that
// a component needs for its first certificate.
func (s *stage) authority(of *localca.Authority) string {
	s.t.Helper()
	var used atomic.Bool
	api := http.NewServeMux()
	send := func(w http.ResponseWriter, status int, body any, err error) {
		if err != nil {
			s.t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if err := json.MarshalWrite(w, body); err != nil {
			s.t.Error(err)
		}
	}
	api.HandleFunc("GET /v1/tenants/test/bundles/"+identity.PostQuantum, func(w http.ResponseWriter, r *http.Request) {
		bundle, err := of.Bundle(r.Context())
		send(w, http.StatusOK, bundle, err)
	})
	api.HandleFunc("GET /v1/tenants/test/authorities/"+localca.ID+"/lists/0",
		func(w http.ResponseWriter, r *http.Request) {
			list, err := of.RevocationList(r.Context(), localca.ID, 0)
			text := pem.EncodeToMemory(&pem.Block{Type: "X509 CRL", Bytes: list})
			send(w, http.StatusOK, map[string]string{"crl": string(text)}, err)
		})
	api.HandleFunc("POST /v1/tenants/test/credential-enrolments", func(w http.ResponseWriter, r *http.Request) {
		var order struct {
			Credential string `json:"credential"`
			Request    string `json:"csr"`
		}
		err := json.UnmarshalRead(r.Body, &order)
		if err != nil || order.Credential != once || used.Swap(true) {
			send(w, http.StatusForbidden, map[string]string{"code": "CREDENTIAL_INVALID"}, err)
			return
		}
		issued, err := of.Issue(identity.Name{Installation: "test", Component: s.name}, order.Request)
		send(w, http.StatusCreated, issued, err)
	})
	return s.Listen("k22", false, api)
}

// file writes a file and returns its path.
func (s *stage) file(name string, content []byte) string {
	s.t.Helper()
	path := filepath.Join(s.t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		s.t.Fatal(err)
	}
	return path
}

// description writes the file about the installation and returns its path.
func (s *stage) description() string {
	s.t.Helper()
	units := make([]map[string]any, 0, len(s.units))
	for workload, addresses := range s.units {
		units = append(units, map[string]any{"workload": workload, "addresses": addresses})
	}
	content := map[string]any{"installation": "test", "units": units}
	if s.database != "" {
		content["database"] = s.database
	}
	if s.events != "" {
		content["events"] = s.events
	}
	text, err := json.Marshal(content)
	if err != nil {
		s.t.Fatal(err)
	}
	return s.file("installation.json", text)
}

// check starts the program with the given options, compares what it returns, and reads its report.
func (s *stage) check(expected int, options ...string) *report {
	s.t.Helper()
	path := filepath.Join(s.t.TempDir(), "report.json")
	arguments := append([]string{
		"readiness", "-bundle-key", s.key, "-credential", s.credential, "-report", path,
	}, options...)
	var output, problems bytes.Buffer
	if returned := run(s.t.Context(), append(arguments, s.description()), &output, &problems); returned != expected {
		s.t.Errorf("the program returned %d instead of %d\n%s%s", returned, expected, &output, &problems)
	}
	document, err := os.ReadFile(path) //nolint:gosec // the file of this test
	if err != nil {
		s.t.Fatalf("there is no report: %v\n%s", err, &problems)
	}
	read := &report{t: s.t, text: output.String()}
	if err := json.Unmarshal(document, read); err != nil {
		s.t.Fatal(err)
	}
	return read
}

// report is a report as somebody else reads it.
type report struct {
	Result string `json:"result"`
	Items  []struct {
		ID       string              `json:"id"`
		Result   string              `json:"result"`
		ToDo     string              `json:"to_do"`
		Findings []map[string]string `json:"findings"`
	} `json:"items"`

	t    *testing.T
	text string
}

// says checks that an item has a finding with a result and a sentence, which people can read as well.
func (r *report) says(item, result, sentence string) {
	r.t.Helper()
	if !strings.Contains(r.text, sentence) {
		r.t.Errorf("there is no %q in\n%s", sentence, r.text)
	}
	for _, each := range r.Items {
		for _, finding := range each.Findings {
			said := finding["subject"] + ": " + finding["text"] + "\n" + finding["cause"]
			if each.ID == item && finding["result"] == result && strings.Contains(said, sentence) {
				return
			}
		}
	}
	r.t.Errorf("%s does not say %q with the result %s in\n%s", item, sentence, result, r.text)
}
