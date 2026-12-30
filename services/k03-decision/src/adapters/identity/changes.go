// What K02 reports about changes: facts that are no longer right leave the memory at once.

package identity

import (
	_ "embed"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
)

// The subjects that report changes of what K03 knows.
const (
	Persons     = "mycelvion.k02.persons"
	Revocations = "mycelvion.k02.revocations"
)

//go:embed generated/k02.events.v1.json
var eventsText []byte

// Events is the contract of the events of K02.
var Events = contract.MustLoad(eventsText)

// Watch lets the cache forget what K02 reports as changed. Every instance needs every event, so it
// watches and does not follow. An event that gets lost while the transport is away costs nothing but
// time: facts end after ten seconds anyway.
func Watch(bus *events.Bus, cache *facts.Cache) error {
	forget := func(event events.Event) { changed(cache, event) }
	return errors.Join(bus.Watch(Events, Persons, forget), bus.Watch(Events, Revocations, forget))
}

// changed drops the facts an event is about.
func changed(cache *facts.Cache, event events.Event) {
	var about struct {
		// Person is in the events about people, Kind and ID in those about cut-offs.
		Person wire.Pseudonym `json:"person"`
		Kind   string         `json:"kind"`
		ID     string         `json:"id"`
	}
	err := event.Decode(&about)
	switch {
	case err != nil || about.Kind == "area":
		// It could be about anybody.
		cache.ForgetAll()
	case about.Person != "":
		cache.Forget(about.Person)
	case about.Kind == "principal":
		cache.Forget(wire.Pseudonym(about.ID))
	}
}
