// Package datarequests is what K02 does with the requests of people that K17 sends (K02 LLD 3.7). K17 asks
// K02 first in an erasure: from then on nobody can act under the pseudonym. What all components with
// personal data do in the same way is in libs/go-privacy.
package datarequests

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/personal"
)

const (
	// page is how many agents K17 gets at once (contract k02.identity.v1).
	page = 200
	// note is what the data protection officer reads when something has to be corrected, or when a person
	// objects.
	note = "Names, groups and the manager come from the identity provider of the organisation and are corrected " +
		"there; K02 takes them over. Who answers for an agent is changed in K01, and so is what an agent may do " +
		"for the person."
)

// Names opens the names of a person; names.Vault does.
type Names interface {
	Open(ctx context.Context, person *directory.Person) (directory.Names, error)
}

// Delegated knows what people let agents do; postgres.Delegations does.
type Delegated interface {
	// To returns what a person lets some agents do or has let them do, with their own words.
	To(ctx context.Context, person wire.Pseudonym, agents []wire.Pseudonym) ([]delegations.Delegation, error)
}

// Sources is where the desk finds what is sealed in the database.
type Sources struct {
	Names     Names
	Delegated Delegated
}

// Desk carries out the requests, in the database of the unit.
type Desk struct {
	sources  Sources
	journal  *journal.Journal
	database *store.Store
	holder   *privacy.Holder
}

// Follow lets the unit carry out the requests of people from now on.
func Follow(base *unit.Base, parts privacy.Parts, sources Sources, changes *journal.Journal) (*Desk, error) {
	made := &Desk{sources: sources, journal: changes, database: parts.Database}
	holder, err := privacy.Follow(base, parts, privacy.Duties{
		Access: made.access, Erasure: made.erase, Rectification: made.leave, Objection: made.leave,
	})
	if err != nil {
		return nil, err
	}
	made.holder = holder
	return made, nil
}

// access lets K17 fetch what there is with Export.
func (d *Desk) access(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	person, err := postgres.PersonIn(ctx, tx, task.Subject)
	if err != nil || person == nil {
		return privacy.NothingHeld(), err
	}
	return privacy.HandsOver(), nil
}

// erase takes everything but the pseudonym, and it counts only with its proof. Nobody can change the person
// any more by then, and what has happened to them before is proven first, so that the erasure comes last.
func (d *Desk) erase(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	cut, err := postgres.Erase(ctx, tx, task.Subject)
	if err != nil {
		return privacy.Answer{}, err
	}
	if cut == nil {
		return privacy.NothingHeld(), nil
	}
	ended, err := postgres.EraseDelegations(ctx, tx, task.Subject)
	if err != nil {
		return privacy.Answer{}, err
	}
	if err := d.journal.CatchUp(ctx); err != nil {
		return privacy.Answer{}, err
	}
	proof, err := d.journal.ProveAll(ctx, tx, append(ended, journal.OfErasure(task.Subject, *cut)))
	if err != nil {
		return privacy.Answer{}, err
	}
	return privacy.Done(privacy.Proof{Evidence: []wire.EvidenceRef{proof}}), nil
}

// leave leaves the decision to the controller.
func (d *Desk) leave(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	person, err := postgres.PersonIn(ctx, tx, task.Subject)
	if err != nil || person == nil {
		return privacy.NothingHeld(), err
	}
	return privacy.LeavesOpen(note, privacy.Proof{}), nil
}

// Export implements api.Exports.
func (d *Desk) Export(ctx context.Context, request *server.Request) (made personal.Page, err error) {
	var person *directory.Person
	after := request.Query.Get("after")
	err = d.database.Read(ctx, func(tx pgx.Tx) error {
		subject, err := d.holder.Person(ctx, tx, request)
		if err != nil {
			return err
		}
		person, made, err = read(ctx, tx, subject, after)
		return err
	})
	if err != nil || person == nil {
		return made, err
	}
	if err := d.delegated(ctx, person.Pseudonym, made.Agents); err != nil || after != "" {
		return made, err
	}
	opened, err := d.sources.Names.Open(ctx, person)
	made.Person = personal.Of(person, opened)
	return made, err
}

// delegated adds to agents what a person lets them do.
func (d *Desk) delegated(ctx context.Context, person wire.Pseudonym, listed []personal.Agent) error {
	places, names := map[wire.Pseudonym]int{}, make([]wire.Pseudonym, len(listed))
	for index, agent := range listed {
		places[agent.ID], names[index] = index, agent.ID
	}
	found, err := d.sources.Delegated.To(ctx, person, names)
	for _, delegation := range found {
		about := &listed[places[delegation.Agent]]
		about.Delegations = append(about.Delegations, delegation)
	}
	return err
}

// read returns the person and a page without their entry in the directory, whose names are still sealed.
func read(
	ctx context.Context, tx pgx.Tx, subject wire.Pseudonym, after string,
) (person *directory.Person, made personal.Page, err error) {
	made.Agents = []personal.Agent{}
	if person, err = postgres.PersonIn(ctx, tx, subject); err != nil || person == nil {
		return nil, made, err
	}
	if after == "" {
		if made.Sessions, err = postgres.SessionsOf(ctx, tx, subject); err != nil {
			return nil, made, err
		}
	}
	if made.Agents, err = postgres.AgentsOf(ctx, tx, subject, after, page+1); err != nil {
		return nil, made, err
	}
	if len(made.Agents) > page {
		made.Agents = made.Agents[:page]
		made.Next = made.Agents[page-1].ID
	}
	return person, made, nil
}
