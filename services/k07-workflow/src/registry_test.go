// A stand-in for K04 with the workflows of a test.

package main

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/tests/standin"
)

// members are those of a JSON object.
type members = map[string]any

// listed is an entry as K04 answers it.
type listed struct {
	ID          wire.ID        `json:"id"`
	Kind        string         `json:"kind"`
	Subject     string         `json:"subject"`
	Name        string         `json:"name"`
	Area        wire.Area      `json:"area"`
	Owner       wire.Pseudonym `json:"owner"`
	Responsible wire.Pseudonym `json:"responsible"`
	Purpose     string         `json:"purpose"`
	Risk        string         `json:"risk_class"`
	State       string         `json:"state"`
	Created     wire.Timestamp `json:"created"`
}

// kept is a version of an entry with the state of its admission.
type kept struct {
	Entry     wire.ID        `json:"entry"`
	Version   string         `json:"version"`
	Manifest  jsontext.Value `json:"manifest"`
	Hash      wire.Hash      `json:"manifest_hash"`
	Origin    string         `json:"origin"`
	Created   wire.Timestamp `json:"created"`
	CreatedBy wire.Pseudonym `json:"created_by"`

	state string
}

// directory is a K04 that shows an entry to its owner, and to components on their own account.
type directory struct {
	catalogue *problem.Catalogue

	mu       sync.Mutex
	entries  []*listed
	versions []*kept
	// failing is the reason with which an operation fails.
	failing map[string]string
	// used counts the calls of each operation.
	used map[string]int
}

// newDirectory serves a K04 without entries and returns its address.
func newDirectory(t *testing.T, kernel *trusttest.Kernel) (*directory, string) {
	t.Helper()
	made := &directory{catalogue: standin.RegistryErrors(), failing: map[string]string{}, used: map[string]int{}}
	handlers := server.Handlers{}
	for name, answer := range map[string]func(request *server.Request) (*server.Answer, error){
		"listEntries": made.list, "registerEntry": made.register, "registerVersion": made.publish,
		"getVersion": made.version, "requestAdmission": made.propose, "checkAdmission": made.check,
	} {
		handlers[name] = func(_ context.Context, request *server.Request) (*server.Answer, error) {
			made.mu.Lock()
			defer made.mu.Unlock()
			made.used[name]++
			if reason := made.failing[name]; reason != "" {
				return nil, made.catalogue.New(reason, problem.WithDetail("because of the test"))
			}
			return answer(request)
		}
	}
	return made, kernel.Serve("k04", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k04"),
		Provided: []server.Provided{{Contract: registry.Contract, Handlers: handlers}},
	})
}

// list answers with the entries that a query names.
func (d *directory) list(request *server.Request) (*server.Answer, error) {
	found, query := []*listed{}, request.Query
	for _, each := range d.entries {
		call := request.Call
		sees := call.Token == nil && call.Purpose == "system.admissions" ||
			call.Token != nil && call.Token.Subject == each.Owner
		if sees && each.Kind == query.Get("kind") && string(each.Area) == query.Get("area") &&
			(!query.Has("subject") || each.Subject == query.Get("subject")) {
			found = append(found, each)
		}
	}
	return server.JSON(http.StatusOK, found), nil
}

// register adds an entry, of which there is only one active for each name.
func (d *directory) register(request *server.Request) (*server.Answer, error) {
	var made listed
	if err := request.Decode(&made); err != nil {
		return nil, err
	}
	for _, each := range d.entries {
		if each.Subject == made.Subject && each.Area == made.Area && each.State == "active" {
			return nil, d.catalogue.New("conflict.subject_taken", problem.WithDetail("another entry has this subject"))
		}
	}
	made.ID, made.State, made.Created = wire.NewID(), "active", wire.Now()
	d.entries = append(d.entries, &made)
	return server.JSON(http.StatusCreated, made), nil
}

// publish adds a version, which never changes.
func (d *directory) publish(request *server.Request) (*server.Answer, error) {
	made := kept{Entry: wire.ID(request.Path["entry"]), Origin: "human", Created: wire.Now(), state: "none"}
	if err := request.Decode(&made); err != nil {
		return nil, err
	}
	if d.find(made.Entry, made.Version) != nil {
		return nil, d.catalogue.New("conflict.version_exists")
	}
	canonical, err := wire.CanonicalJSON(made.Manifest)
	if err != nil {
		return nil, err
	}
	made.Hash, made.CreatedBy = wire.SHA256(canonical), request.Call.Token.Subject
	d.versions = append(d.versions, &made)
	return server.JSON(http.StatusCreated, made), nil
}

// version answers with one version.
func (d *directory) version(request *server.Request) (*server.Answer, error) {
	if found := d.find(wire.ID(request.Path["entry"]), request.Path["version"]); found != nil {
		return server.JSON(http.StatusOK, found), nil
	}
	return nil, d.catalogue.New("invalid.not_found")
}

// propose notes that somebody asks for an admission.
func (d *directory) propose(request *server.Request) (*server.Answer, error) {
	var wanted struct {
		Entry   wire.ID   `json:"entry"`
		Version string    `json:"version"`
		Area    wire.Area `json:"area"`
	}
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	found := d.find(wanted.Entry, wanted.Version)
	if found == nil || found.state == "proposed" {
		return nil, d.catalogue.New("conflict.state")
	}
	found.state = "proposed"
	return server.JSON(http.StatusCreated, members{
		"id": wire.NewID(), "entry": wanted.Entry, "version": wanted.Version, "area": wanted.Area, "limits": members{},
		"state": found.state, "valid_until": "2027-12-31", "manifest_hash": found.Hash,
		"requested_by": request.Call.Token.Subject, "requested": wire.Now(), "changed": wire.Now(),
	}), nil
}

// check answers about one version, or about the one that is admitted.
func (d *directory) check(request *server.Request) (*server.Answer, error) {
	for _, entry := range d.entries {
		if entry.Subject != request.Query.Get("subject") || string(entry.Area) != request.Query.Get("area") {
			continue
		}
		for _, version := range d.versions {
			wanted := version.Version == request.Query.Get("version") ||
				!request.Query.Has("version") && version.state == "admitted"
			if version.Entry == entry.ID && wanted && version.state != "none" {
				return server.JSON(http.StatusOK, members{
					"admitted": version.state == "admitted", "state": version.state, "entry": entry.ID,
					"version": version.Version, "manifest_hash": version.Hash, "max_age": 60,
				}), nil
			}
		}
	}
	return server.JSON(http.StatusOK, members{"admitted": false, "state": "none", "max_age": 60}), nil
}

// find returns a version, or nil.
func (d *directory) find(entry wire.ID, number string) *kept {
	for _, each := range d.versions {
		if each.Entry == entry && each.Version == number {
			return each
		}
	}
	return nil
}

// admit lets a second person admit a version of a workflow. It takes the place of the one in force.
func (d *directory) admit(t *testing.T, name, number string) {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	at := slices.IndexFunc(d.entries, func(entry *listed) bool { return entry.Subject == name })
	if at < 0 || d.find(d.entries[at].ID, number) == nil {
		t.Fatalf("K04 does not have %s in version %s", name, number)
	}
	for _, each := range d.versions {
		if each.Entry == d.entries[at].ID && each.state == "admitted" {
			each.state = "superseded"
		}
	}
	d.find(d.entries[at].ID, number).state = "admitted"
}

// add puts an admitted workflow into K04 past K07.
func (d *directory) add(t *testing.T, name string, area wire.Area, manifest members) {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	text, err := wire.Canonical(manifest)
	if err != nil {
		t.Fatal(err)
	}
	entry := &listed{
		ID: wire.NewID(), Kind: "workflow", Subject: name, Name: name, Area: area, Owner: author, Responsible: author,
		Purpose: "act-on-behalf", Risk: "limited", State: "active", Created: wire.Now(),
	}
	d.entries = append(d.entries, entry)
	d.versions = append(d.versions, &kept{
		Entry: entry.ID, Version: "1.0.0", Manifest: text, Hash: wire.SHA256(text), Origin: "human",
		Created: wire.Now(), CreatedBy: author, state: "admitted",
	})
}

// fail lets an operation fail with a reason. An empty one ends that.
func (d *directory) fail(operation, reason string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failing[operation] = reason
}

// calls returns how often an operation was called.
func (d *directory) calls(operation string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.used[operation]
}

// retire ends the entry of a workflow.
func (d *directory) retire(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, each := range d.entries {
		if each.Subject == name {
			each.State = "retired"
		}
	}
}
