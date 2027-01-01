// A stand-in for K04 with the agents and knowledge spaces of a test.

package main

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/tests/standin"
)

// listed is an entry as K04 answers it, and the key with which somebody has registered it.
type listed struct {
	entries.Entry
	Subject string         `json:"subject"`
	Name    string         `json:"name"`
	CostRef string         `json:"cost_ref,omitzero"`
	Created wire.Timestamp `json:"created"`

	key string
	// admitted is the version in force, and allowed are the action types of its admission.
	admitted string
	allowed  []string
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
	// refusal is the reason with which K04 refuses to register something.
	refusal string
}

// newDirectory serves a K04 without entries and returns its address.
func newDirectory(t *testing.T, kernel *trusttest.Kernel) (*directory, string) {
	t.Helper()
	made := &directory{t: t, catalogue: standin.RegistryErrors(), versions: map[string]members{}}
	return made, kernel.Serve("k04", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k04"),
		Provided: []server.Provided{{Contract: registry.Contract, Handlers: server.Handlers{
			"listEntries": made.locked(made.list), "registerEntry": made.locked(made.register),
			"getEntry": made.locked(made.entry), "getVersion": made.locked(made.version),
			"checkAdmission": made.locked(made.check), "registerVersion": made.locked(made.publish),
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

// publish adds a version, which never changes.
func (d *directory) publish(request *server.Request) (*server.Answer, error) {
	if d.refusal != "" {
		return nil, d.catalogue.New(d.refusal, problem.WithDetail("K04 does not take the version"))
	}
	var wanted struct {
		Version  string  `json:"version"`
		Manifest members `json:"manifest"`
		Note     string  `json:"change_note"`
		Run      wire.ID `json:"test_run"`
	}
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	name := request.Path["entry"] + "@" + wanted.Version
	if d.versions[name] != nil {
		return nil, d.catalogue.New("conflict.version_exists")
	}
	d.versions[name] = d.newVersion(wire.ID(request.Path["entry"]), wanted.Version, wanted.Manifest, members{
		"change_note": wanted.Note, "test_run": wanted.Run, "created_by": request.Call.Token.Subject,
	})
	return server.JSON(http.StatusCreated, d.versions[name]), nil
}

// check says which version of an entry is admitted. An agent never is, because K08 does not ask about one.
func (d *directory) check(request *server.Request) (*server.Answer, error) {
	for _, each := range d.entries {
		if each.Kind == request.Query.Get("kind") && each.Subject == request.Query.Get("subject") &&
			string(each.Area) == request.Query.Get("area") && each.admitted != "" {
			return server.JSON(http.StatusOK, members{
				"admitted": true, "state": "admitted", "entry": each.ID, "version": each.admitted, "max_age": 60,
				"limits": members{"action_types": append([]string{}, each.allowed...)},
			}), nil
		}
	}
	return server.JSON(http.StatusOK, members{"admitted": false, "state": "none", "max_age": 60}), nil
}

// agents returns the agents so far.
func (d *directory) agents() []listed {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(d.entries), func(each listed) bool { return each.Kind != "agent" })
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

// newVersion returns a version of an entry, with some members changed.
func (d *directory) newVersion(entry wire.ID, number string, manifest, changes members) members {
	text, err := wire.Canonical(manifest)
	if err != nil {
		d.t.Errorf("manifest of a version: %v", err)
	}
	made := members{
		"entry": entry, "version": number, "manifest": manifest, "manifest_hash": wire.SHA256(text),
		"origin": "human", "created": wire.Now(), "created_by": owner,
	}
	maps.Copy(made, changes)
	return made
}

// addVersion adds a version of an entry, with some members changed.
func (d *directory) addVersion(entry wire.ID, number string, manifest, changes members) {
	d.t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.versions[string(entry)+"@"+number] = d.newVersion(entry, number, manifest, changes)
}

// versionOf returns a version of an entry, or nil.
func (d *directory) versionOf(entry wire.ID, number string) members {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.versions[string(entry)+"@"+number]
}

// addSpace adds an admitted knowledge space.
func (d *directory) addSpace(name, writers string) {
	d.t.Helper()
	d.admit("knowledge_space", name, "1.0.0", members{"writers": writers})
}

// admit adds an entry with an admitted version, or replaces the admitted version of one that is there.
func (d *directory) admit(kind, name, number string, manifest members, allowed ...string) wire.ID {
	d.t.Helper()
	made := listed{Entry: entries.Entry{
		ID: wire.NewID(), Kind: kind, Area: "works", Owner: colleague, Responsible: colleague,
		Purpose: "answer-question", Risk: "limited", State: "active",
	}, Subject: name, Name: name, Created: wire.Now(), admitted: number, allowed: allowed}
	d.mu.Lock()
	place := slices.IndexFunc(d.entries, func(each listed) bool { return each.Kind == kind && each.Subject == name })
	if place < 0 {
		d.entries = append(d.entries, made)
	} else {
		made.ID = d.entries[place].ID
		d.entries[place] = made
	}
	d.mu.Unlock()
	d.addVersion(made.ID, number, manifest, nil)
	return made.ID
}
