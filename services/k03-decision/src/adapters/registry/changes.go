// What K04 reports about changes: an admission that has changed leaves the memory at once.

package registry

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
)

// Changes is the subject that reports changes of admissions.
const Changes = "mycelvion.k04.admissions"

//go:embed generated/k04.events.v1.json
var eventsText []byte

// Events is the contract of the events of K04.
var Events = contract.MustLoad(eventsText)

// Watch lets the memory forget what K04 reports as changed. Every instance needs every event, so it
// watches and does not follow. When an event gets lost, an answer is used for a minute at most.
func Watch(bus *events.Bus, admissions *facts.Admissions) error {
	return bus.Watch(Events, Changes, func(event events.Event) { changed(admissions, event) })
}

// changed drops the admission an event is about.
func changed(admissions *facts.Admissions, event events.Event) {
	var about struct {
		Kind    string    `json:"kind"`
		Subject string    `json:"subject"`
		Area    wire.Area `json:"area"`
	}
	if err := event.Decode(&about); err != nil {
		// It could be about anything.
		admissions.ForgetAll()
		return
	}
	admissions.Forget(facts.Registered{Kind: about.Kind, Subject: about.Subject, Area: about.Area})
}
