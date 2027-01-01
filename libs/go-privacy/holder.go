// The holder in a unit: how it is made, and the requests that K17 sends it.

package privacy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// name is that of the notice and of the part of the unit.
const name = "data requests"

// Parts are what the unit gives this library.
type Parts struct {
	// Calls is a client for Provider.
	Calls *client.Client
	// Database has the tables of Tables.
	Database *store.Store
	// Bus is the connection of the unit to the event transport.
	Bus *events.Bus
	// Own is the contract of the component with the export that the registry of the holders names; nil
	// when it names none.
	Own *contract.Contract
	// Ended hears how a request of somebody has ended, whether or not the component had to do with it. It
	// runs in the transaction in which the library notes the end; after an error the event comes again.
	// Only K01 needs it, because it tells the person (K01 LLD 5.1); for every other component it is nil.
	Ended func(ctx context.Context, tx pgx.Tx, end End) error
}

// End is what became of a request of a person.
type End struct {
	// Event is the identifier of the event, and the same when it comes again.
	Event   wire.ID
	At      time.Time
	Request wire.ID
	Kind    Kind
	Subject wire.Pseudonym
	// Rejected says that the controller has refused the request; otherwise K17 has completed it.
	Rejected bool
}

// Holder carries out the requests of people in a component.
type Holder struct {
	parts  Parts
	base   *unit.Base
	own    holders.Holder
	export *contract.Operation
	duties Duties
	holds  *Holds

	// lost is what the component has to erase again after a restore.
	lost comparison

	// wake ends the pause between two rounds.
	wake    chan struct{}
	tidied  time.Time
	waits   telemetry.Gauge
	learned telemetry.Counter

	mu     sync.Mutex
	fault  error
	reason error
}

// Follow makes a unit carry out the requests of people from now on; call it once in Build. The start
// ends with an error when the component is not in the registry of the holders, lacks a duty, or does not
// give the export that the registry names.
func Follow(base *unit.Base, parts Parts, duties Duties) (*Holder, error) {
	holds, err := NewHolds(base.Name.Component, parts.Calls)
	if err != nil {
		return nil, err
	}
	for _, kind := range []Kind{Access, Erasure, Rectification, Objection} {
		if _, err := duties.of(kind); err != nil {
			return nil, err
		}
	}
	made := &Holder{
		parts: parts, base: base, duties: duties, holds: holds, wake: make(chan struct{}, 1),
		waits:   base.Telemetry.Gauge("data-requests.waiting", "{request}", telemetry.Kind),
		learned: base.Telemetry.Counter("data-requests.confirmed", "{request}", telemetry.Kind, telemetry.Outcome),
	}
	made.lost.state = errNotCompared
	made.own, _ = holders.Find(base.Name.Component)
	if made.export, err = export(made.own, parts.Own); err != nil {
		return nil, err
	}
	if err := parts.Bus.Follow(Events, Subject, made.take); err != nil {
		return nil, err
	}
	base.Health.AddNotice(name, made.Fault)
	base.Health.AddNotice(repetition, made.lost.missing)
	base.Go(name, made.run)
	base.Go(repetition, made.compare)
	return made, nil
}

// export returns the operation from which K17 gets the data of a person, or nil when the registry of
// the holders names none.
func export(own holders.Holder, provided *contract.Contract) (*contract.Operation, error) {
	if own.Export == nil {
		return nil, nil
	}
	if provided != nil && provided.Name == own.Export.Contract {
		if found, known := provided.Operation(own.Export.Operation); known {
			return found, nil
		}
	}
	return nil, fmt.Errorf("the registry of the holders names %s of %s, which the component does not give",
		own.Export.Operation, own.Export.Contract)
}

// take keeps a request, or what became of it. Other events are for K21.
func (h *Holder) take(ctx context.Context, event events.Event) error {
	var said struct {
		Task

		Holders []string `json:"holders"`
		Round   int      `json:"round"`
	}
	if err := event.Decode(&said); err != nil {
		return err
	}
	err := h.parts.Database.Write(ctx, func(tx pgx.Tx) error {
		var err error
		switch event.Type {
		case "k17.request.opened", "k17.request.resumed":
			if slices.Contains(said.Holders, h.own.Component) {
				_, err = tx.Exec(ctx, accept, string(said.Request), string(said.Kind), string(said.Subject),
					said.Due.Time, max(said.Round, 1))
			}
		case "k17.request.completed", "k17.request.rejected":
			err = h.close(ctx, tx, End{
				Event: event.ID, At: event.Time.Time, Request: said.Request, Kind: said.Kind, Subject: said.Subject,
				Rejected: event.Type == "k17.request.rejected",
			})
		}
		return err
	})
	if err != nil {
		return err
	}
	h.hurry()
	return nil
}

// hurry ends the pause between two rounds.
func (h *Holder) hurry() {
	select {
	case h.wake <- struct{}{}:
	default: // The next round is due already.
	}
}

// close notes the end of a request, and tells the unit when it wants to know.
func (h *Holder) close(ctx context.Context, tx pgx.Tx, ended End) error {
	statement := end
	if ended.Rejected {
		statement = drop
	}
	if _, err := tx.Exec(ctx, statement, string(ended.Request)); err != nil || h.parts.Ended == nil {
		return err
	}
	return h.parts.Ended(ctx, tx, ended)
}

// Fault says why requests of people cannot be carried out or confirmed; nil if nothing is wrong.
func (h *Holder) Fault() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.fault
}

// Person returns whose data an export hands to K17, for the handler of the operation that the registry
// names. Its path has the request. A request that K17 has not sent, that is not one for access, or that
// ended long ago is answered like one that does not exist.
func (h *Holder) Person(ctx context.Context, tx pgx.Tx, asked *server.Request) (wire.Pseudonym, error) {
	if asked.Call.Purpose != Purpose {
		return "", h.base.Catalogue.New("forbidden.denied",
			problem.WithCause(fmt.Errorf("an export for the purpose %q", asked.Call.Purpose)))
	}
	var subject string
	err := tx.QueryRow(ctx, exporting, asked.Path["request"]).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", h.base.Catalogue.New("invalid.not_found")
	}
	return wire.Pseudonym(subject), err
}
