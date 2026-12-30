// Package events carries what happened in a component to the consumers its contract names, over
// NATS JetStream (ADR-0036). Nothing relies on events for proof or for a halt.
package events

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// MediaType is the form of an event on the transport.
const MediaType = "application/cloudevents+json"

// Event is a CloudEvent 1.0. Its JSON form may wait in an outbox until it is published.
type Event struct {
	SpecVersion string         `json:"specversion"`
	ID          wire.ID        `json:"id"`
	Source      string         `json:"source"`
	Type        string         `json:"type"`
	Time        wire.Timestamp `json:"time"`
	Data        jsontext.Value `json:"data"`
}

// New returns an event of a contract and checks it. The source is the name of the publisher. The
// identifier belongs to the change the event reports: consumers recognise a repeat by it.
func New(own *contract.Contract, source string, id wire.ID, kind string, data any) (Event, error) {
	text, err := json.Marshal(data)
	if err != nil {
		return Event{}, fmt.Errorf("event %s: %w", kind, err)
	}
	made := Event{SpecVersion: "1.0", ID: id, Source: source, Type: kind, Time: wire.Now(), Data: text}
	_, _, err = made.form(own)
	return made, err
}

// Decode reads the data of the event.
func (e Event) Decode(into any) error {
	if err := json.Unmarshal(e.Data, into); err != nil {
		return fmt.Errorf("data of event %s: %w", e.Type, err)
	}
	return nil
}

// form returns the subject and the text of an event that matches the contract.
func (e Event) form(own *contract.Contract) (string, []byte, error) {
	declared, known := own.Event(e.Type)
	if !known {
		return "", nil, fmt.Errorf("%s has no event %.80q", own.Name, e.Type)
	}
	text, err := json.Marshal(e)
	if err != nil {
		return "", nil, fmt.Errorf("event %s: %w", e.Type, err)
	}
	if err := declared.Check(text); err != nil {
		return "", nil, fmt.Errorf("event %s: %w", e.Type, err)
	}
	return declared.Subject, text, nil
}

// parse reads an event that came over a subject and checks it against the contract of its provider.
func parse(provider *contract.Contract, subject string, text []byte) (Event, error) {
	var received Event
	if err := json.Unmarshal(text, &received); err != nil {
		return Event{}, &contract.Fault{Place: "event", Fields: []string{"is not a CloudEvent"}}
	}
	declared, known := provider.Event(received.Type)
	if !known || declared.Subject != subject {
		return received, &contract.Fault{Place: "event", Fields: []string{"type"}}
	}
	return received, declared.Check(text)
}
