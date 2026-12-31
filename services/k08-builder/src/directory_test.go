// A stand-in for K04 with the agents and knowledge spaces of a test.

package main

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
)

// listed is an entry as K04 answers it, and the key with which somebody has registered it.
type listed struct {
	entries.Entry
	Subject string         `json:"subject"`
	Name    string         `json:"name"`
	Purpose string         `json:"purpose"`
	CostRef string         `json:"cost_ref,omitzero"`
	Created wire.Timestamp `json:"created"`

	key string
}

// directory shows an entry to its owner, its responsible person and the auditor, as the rules of a new
// installation do, and to components on their own account.
type directory struct {
	t         *testing.T
	catalogue *problem.Catalogue

	mu       sync.Mutex
	entries  []listed
	versions map[string]members
	// failure is the reason with which every operation fails.
	failure string
	// refusal is the reason with which K04 refuses a registration.
	refusal string
}

// newDirectory serves a K04 without entries and returns its address.
func newDirectory(t *testing.T, kernel *trusttest.Kernel) (*directory, string) {
	t.Helper()
	made := &directory{t: t, catalogue: servicetest.Catalogue(t, "k04"), versions: map[string]members{}}
	return made, kernel.Serve("k04", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k04"),
		Provided: []server.Provided{{Contract: registry.Contract, Handlers: server.Handlers{
			"listEntries": made.locked(made.list), "registerEntry": made.locked(made.register),
			"getEntry": made.locked(made.entry), "getVersion": made.locked(made.version),
			"checkAdmission": made.locked(made.check),
		}}},
	})
}

// locked lets one request in after the other, and none during a failure.
func (d *directory) locked(answer func(request *server.Request) (*server.Answer, error)) server.Handler {
	return func(_ context.Context, request *server.Request) (*server.Answer, error) {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.failure != "" {
			return nil, d.catalogue.New(d.failure)
		}
		return answer(request)
	}
}

// visible reports whether the caller may read an entry.
func (e *listed) visible(call callctx.Call) bool {
	if call.Token == nil {
		return call.Purpose == "system.admissions"
	}
	who := call.Token.Subject
	return e.Area == call.Token.Area && (e.Owner == who || e.Responsible == who || who == auditor)
}

// list answers with a page of the entries of a kind.
func (d *directory) list(request *server.Request) (*server.Answer, error) {
	limit, err := strconv.Atoi(request.Query.Get("limit"))
	if err != nil {
		return nil, err
	}
	page := []listed{}
	for _, each := range d.entries {
		if len(page) < limit && each.visible(request.Call) && each.Kind == request.Query.Get("kind") &&
			string(each.ID) > request.Query.Get("after") {
			page = append(page, each)
		}
	}
	return server.JSON(http.StatusOK, page), nil
}

// register adds an entry once for each key.
func (d *directory) register(request *server.Request) (*server.Answer, error) {
	if d.refusal != "" {
		return nil, d.catalogue.New(d.refusal, problem.WithDetail("purpose: nobody knows it"))
	}
	made := listed{key: request.Header.Get("Idempotency-Key")}
	for _, each := range d.entries {
		if each.key == made.key {
			return server.JSON(http.StatusCreated, each), nil
		}
	}
	if err := request.Decode(&made); err != nil {
		return nil, err
	}
	made.ID, made.State, made.Created = wire.NewID(), "active", wire.Now()
	made.Subject = string(made.ID)
	d.entries = append(d.entries, made)
	return server.JSON(http.StatusCreated, made), nil
}

// entry answers with one entry.
func (d *directory) entry(request *server.Request) (*server.Answer, error) {
	for _, each := range d.entries {
		if string(each.ID) == request.Path["entry"] && each.visible(request.Call) {
			return server.JSON(http.StatusOK, each), nil
		}
	}
	return nil, d.catalogue.New("invalid.not_found")
}

// version answers with one version. Whoever may not read its entry never gets here in these tests.
func (d *directory) version(request *server.Request) (*server.Answer, error) {
	if found, known := d.versions[request.Path["entry"]+"@"+request.Path["version"]]; known {
		return server.JSON(http.StatusOK, found), nil
	}
	return nil, d.catalogue.New("invalid.not_found")
}

// check says that every knowledge space with an entry is admitted, in its version 1.0.0.
func (d *directory) check(request *server.Request) (*server.Answer, error) {
	for _, each := range d.entries {
		if each.Kind == request.Query.Get("kind") && each.Subject == request.Query.Get("subject") &&
			string(each.Area) == request.Query.Get("area") {
			return server.JSON(http.StatusOK, members{
				"admitted": true, "state": "admitted", "entry": each.ID, "version": "1.0.0", "max_age": 60,
			}), nil
		}
	}
	return server.JSON(http.StatusOK, members{"admitted": false, "state": "none", "max_age": 60}), nil
}

// all returns the entries so far.
func (d *directory) all() []listed {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]listed(nil), d.entries...)
}

// change changes an entry.
func (d *directory) change(id wire.ID, how func(entry *listed)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for index := range d.entries {
		if d.entries[index].ID == id {
			how(&d.entries[index])
		}
	}
}

// fail lets every operation fail with a reason, or K04 refuse registrations with one. Empty ones end that.
func (d *directory) fail(failure, refusal string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failure, d.refusal = failure, refusal
}

// addVersion adds a version of an entry, with some members changed.
func (d *directory) addVersion(entry wire.ID, number string, manifest, changes members) {
	d.t.Helper()
	text, err := wire.Canonical(manifest)
	if err != nil {
		d.t.Fatal(err)
	}
	made := members{
		"entry": entry, "version": number, "manifest": manifest, "manifest_hash": wire.SHA256(text),
		"origin": "human", "created": wire.Now(), "created_by": owner,
	}
	for name, value := range changes {
		made[name] = value
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.versions[string(entry)+"@"+number] = made
}

// addSpace adds an admitted knowledge space.
func (d *directory) addSpace(name, writers string) {
	d.t.Helper()
	id := wire.NewID()
	d.mu.Lock()
	d.entries = append(d.entries, listed{Entry: entries.Entry{
		ID: id, Kind: "knowledge_space", Area: "works", Owner: colleague, Responsible: colleague,
		Risk: "limited", State: "active",
	}, Subject: name, Name: name, Purpose: "answer-question", Created: wire.Now()})
	d.mu.Unlock()
	d.addVersion(id, "1.0.0", members{"writers": writers}, nil)
}
