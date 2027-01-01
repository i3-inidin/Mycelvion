// The stand-in for what K02 knows about people.

package main

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// known is what K02 knows about somebody: their state, and since when they may not use the platform.
type known struct {
	state string
	cut   time.Time
}

// directory answers questions about people as K02 does. At first it knows nobody.
type directory struct {
	address   string
	catalogue *problem.Catalogue

	mu      sync.Mutex
	people  map[wire.Pseudonym]known
	failure string
	asked   int
}

func startDirectory(t *testing.T, kernel *trusttest.Kernel) *directory {
	t.Helper()
	made := &directory{catalogue: servicetest.Catalogue(t, "k02"), people: map[wire.Pseudonym]known{}}
	made.address = kernel.Serve("k02", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k02"),
		Provided: []server.Provided{{
			Contract: tokens.Contract, Handlers: server.Handlers{"getFacts": made.getFacts},
		}},
	})
	return made
}

// getFacts answers the operation of the same name.
func (d *directory) getFacts(_ context.Context, request *server.Request) (*server.Answer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked++
	if d.failure != "" {
		return nil, d.catalogue.New(d.failure)
	}
	person := wire.Pseudonym(request.Path["principal"])
	found, exists := d.people[person]
	if !exists {
		return nil, d.catalogue.New("invalid.not_found")
	}
	answer := map[string]any{
		"principal": person, "kind": "person", "state": found.state, "areas": []string{}, "groups": []string{},
		"as_of": wire.Now(),
	}
	if !found.cut.IsZero() {
		answer["revoked_before"] = wire.At(found.cut)
	}
	return server.JSON(http.StatusOK, answer), nil
}

// know changes what K02 knows about a person.
func (d *directory) know(person wire.Pseudonym, state string, cut time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.people[person] = known{state, cut}
}

// forget lets K02 know nothing of a person any more, as after a restore.
func (d *directory) forget(person wire.Pseudonym) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.people, person)
}

// fail lets every question fail with a reason; an empty one ends that.
func (d *directory) fail(reason string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failure = reason
}

// questions returns how often K02 was asked.
func (d *directory) questions() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.asked
}
