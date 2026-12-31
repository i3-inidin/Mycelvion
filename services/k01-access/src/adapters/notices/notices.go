// Package notices tells people what has happened in other components (K01 LLD 5.1): that there is an
// incident about something for which they answer (K21), and that a request about their own data has ended
// (K17). It also learns from K02 who has left, because nothing reaches them any more.
package notices

import (
	"context"
	_ "embed"
	"fmt"
	"net/url"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/message"
)

const (
	// IncidentSubject carries what becomes of incidents.
	IncidentSubject = "mycelvion.k21.incidents"
	// PersonSubject carries who comes and who leaves.
	PersonSubject = "mycelvion.k02.persons"

	// operations is the role that handles the incidents of an area (K21 LLD 2.4).
	operations = "incident-admins"
	purpose    = "system.messages"
)

var (
	//go:embed generated/k21.report.v1.json
	incidentsText []byte
	//go:embed generated/k02.events.v1.json
	personsText []byte
)

var (
	// Incidents is the contract with the events of K21.
	Incidents = contract.MustLoad(incidentsText)
	// Persons is the contract with the events of K02.
	Persons = contract.MustLoad(personsText)
)

// Queue takes the messages; postgres.Messages does.
type Queue interface {
	// Notify puts a message into the queue, once for its ID. One about an incident takes the place of the
	// earlier ones about it.
	Notify(ctx context.Context, given *message.Message) error
	// NotifyIn does so in a transaction.
	NotifyIn(ctx context.Context, tx pgx.Tx, given *message.Message) error
	// Over takes back what people were told about an incident.
	Over(ctx context.Context, incident wire.ID) error
	// Untold counts the open incidents of which somebody does not know who has to.
	Untold(ctx context.Context) (int, error)
	// Leave notes that nothing reaches a person any more, and Return that they are back.
	Leave(ctx context.Context, person wire.Pseudonym) error
	Return(ctx context.Context, person wire.Pseudonym) error
}

// Notices makes messages from events.
type Notices struct {
	queue Queue
	k02   *client.Client

	mu sync.Mutex
	// lacking is why not everybody was told; nil if they were.
	lacking error
}

// New returns the notices for a queue. K02 says who has a role.
func New(queue Queue, k02 *client.Client) *Notices {
	return &Notices{queue: queue, k02: k02}
}

// Follow begins to listen to K21 and K02.
func (n *Notices) Follow(bus *events.Bus) error {
	if err := bus.Follow(Incidents, IncidentSubject, n.incident); err != nil {
		return err
	}
	return bus.Follow(Persons, PersonSubject, n.person)
}

// Ended tells a person how their request has ended (privacy.Parts). After an erasure there is nobody to tell.
func (n *Notices) Ended(ctx context.Context, tx pgx.Tx, end privacy.End) error {
	outcome := message.Completed
	if end.Rejected {
		outcome = message.Rejected
	} else if end.Kind == privacy.Erasure {
		return nil
	}
	event := message.Event{ID: end.Event, At: end.At}
	return n.queue.NotifyIn(ctx, tx, event.OfRequest(end.Request, end.Subject, outcome))
}

// incident tells people of an incident when K21 asks for it, and takes that back when it is closed.
func (n *Notices) incident(ctx context.Context, event events.Event) error {
	var said struct {
		Incident    wire.ID          `json:"incident"`
		Severity    string           `json:"severity"`
		Area        wire.Area        `json:"area"`
		Consequence string           `json:"consequence"`
		State       string           `json:"state"`
		People      []wire.Pseudonym `json:"people"`
		Operations  bool             `json:"operations"`
	}
	if err := event.Decode(&said); err != nil {
		return err
	}
	if event.Type == "k21.incident.closed" {
		return n.queue.Over(ctx, said.Incident)
	}
	if event.Type != "k21.incident.consequence" || said.Consequence != "notify" || said.State != "requested" {
		return nil
	}
	people, untold := said.People, len(said.People) == 0
	if said.Operations {
		members, err := n.members(ctx, said.Area)
		if err != nil {
			return err
		}
		people, untold = append(people, members...), len(members) == 0
	}
	made := message.Event{ID: event.ID, At: event.Time.Time}.OfIncident(
		said.Incident, said.Severity, said.Area, people)
	made.Untold = untold
	return n.queue.Notify(ctx, made)
}

// members returns who handles the incidents of an area. Somebody has the role only in an area, so there is
// nobody for an incident without one.
func (n *Notices) members(ctx context.Context, area wire.Area) (all []wire.Pseudonym, err error) {
	if area == "" {
		return nil, nil
	}
	ctx, cancel := callctx.With(ctx, callctx.NewCall(purpose))
	defer cancel()
	input := client.Input{Path: map[string]string{"group": operations}, Query: url.Values{"area": {string(area)}}}
	for {
		var page struct {
			Members []wire.Pseudonym `json:"members"`
			Next    wire.Pseudonym   `json:"next"`
		}
		_, err := n.k02.Call(ctx, "listGroupMembers", input, &page)
		if received, answered := client.Received(err); answered && received.Code == "k02.invalid.not_found" {
			return nil, nil // Neither the configuration nor the IDM has given the role to anybody.
		}
		if err != nil {
			return nil, err
		}
		all = append(all, page.Members...)
		if page.Next == "" {
			return all, nil
		}
		input.Query.Set("after", string(page.Next))
	}
}

// person notes who has left and who is back. Whoever is suspended can come back, so nothing happens then.
func (n *Notices) person(ctx context.Context, event events.Event) error {
	var said struct {
		Person wire.Pseudonym `json:"person"`
		State  string         `json:"state"`
	}
	if err := event.Decode(&said); err != nil {
		return err
	}
	switch {
	case event.Type == "k02.person.deprovisioned":
		return n.queue.Leave(ctx, said.Person)
	case event.Type == "k02.person.provisioned", said.State == "active":
		return n.queue.Return(ctx, said.Person)
	}
	return nil
}

// Look finds out whether everybody knows of the open incidents who has to.
func (n *Notices) Look(ctx context.Context) error {
	count, err := n.queue.Untold(ctx)
	lacking := err
	if count > 0 {
		lacking = fmt.Errorf("%d open incidents: nobody has the role %s in their area, or they have no area",
			count, operations)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.lacking = lacking
	return err
}

// Lacking says why somebody does not know of an incident who has to, for the health report.
func (n *Notices) Lacking() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.lacking
}
