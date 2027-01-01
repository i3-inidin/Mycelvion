// What the database has about one person: to hand it over, and to erase it (K02 LLD 3.7).

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store/once"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/personal"
)

// The statements about one person. Of somebody who was erased only the pseudonym is left.
const (
	notErased  = personByPseudonym + " AND state <> 'erased'"
	sessionsOf = `SELECT client, signed_in, used, ends FROM session
WHERE person = $1 AND ends > now() ORDER BY signed_in, id`

	agentsOf = `SELECT pseudonym, name, area, state, owner = $1, responsible = $1 FROM agent_definition
WHERE pseudonym > $2::text COLLATE "C" AND (owner = $1 OR responsible = $1
  OR pseudonym IN (SELECT agent FROM oversight_review WHERE reviewer = $1)
  OR pseudonym IN (SELECT agent FROM delegation WHERE delegator = $1))
ORDER BY pseudonym LIMIT $3`
	reviewsOf = `SELECT agent, kind, result, time FROM oversight_review
WHERE reviewer = $1 AND agent = ANY ($2) ORDER BY time, id`

	// The version stops a change of these people that began before and would bring the manager back.
	dropManager = "UPDATE person SET manager = NULL, version = version + 1, updated = now() WHERE manager = $1"
	erasePerson = `UPDATE person SET state = 'erased', subject = NULL, areas = '{}', names_key = NULL,
  names_wrapped = NULL, names = NULL, names_fingerprint = NULL, user_index = NULL, manager = NULL,
  revoked_before = ` + cutOffTime + `, version = version + 1, updated = now()
WHERE pseudonym = $1 AND state <> 'erased' RETURNING revoked_before`
	leaveGroups  = "DELETE FROM membership WHERE person = $1"
	dropSignedIn = "DELETE FROM session WHERE person = $1"
)

// PersonIn returns the person behind a pseudonym, or nil when there is none or they were erased.
func PersonIn(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (*directory.Person, error) {
	return one(ctx, tx, func(row pgx.CollectableRow) (directory.Person, error) { return scanPerson(row) },
		notErased, string(person))
}

// SessionsOf returns where a person is signed in.
func SessionsOf(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) ([]personal.Session, error) {
	return all(ctx, tx, func(row pgx.CollectableRow) (session personal.Session, err error) {
		var signedIn, used, ends time.Time
		err = row.Scan(&session.Client, &signedIn, &used, &ends)
		session.SignedIn, session.Used, session.Ends = wire.At(signedIn), wire.At(used), wire.At(ends)
		return session, err
	}, sessionsOf, string(person))
}

// AgentsOf returns the agents that a person answers for, has reviewed or lets act for them, by their
// pseudonyms and behind a given one, with the reviews of this person.
func AgentsOf(
	ctx context.Context, tx pgx.Tx, person wire.Pseudonym, after string, limit int,
) ([]personal.Agent, error) {
	found, err := all(ctx, tx, func(row pgx.CollectableRow) (personal.Agent, error) {
		agent := personal.Agent{Reviews: []personal.Review{}, Delegations: []delegations.Delegation{}}
		err := row.Scan(&agent.ID, &agent.Name, &agent.Area, &agent.State, &agent.Owner, &agent.Responsible)
		return agent, err
	}, agentsOf, string(person), after, limit)
	if err != nil {
		return nil, err
	}
	places, names := map[wire.Pseudonym]int{}, make([]string, len(found))
	for index, agent := range found {
		places[agent.ID], names[index] = index, string(agent.ID)
	}
	rows, err := tx.Query(ctx, reviewsOf, string(person), names)
	if err != nil {
		return nil, err
	}
	var agent wire.Pseudonym
	var review personal.Review
	var recorded time.Time
	_, err = pgx.ForEachRow(rows, []any{&agent, &review.Kind, &review.Result, &recorded}, func() error {
		review.Time = wire.At(recorded)
		about := &found[places[agent]]
		about.Reviews = append(about.Reviews, review)
		return nil
	})
	return found, err
}

// Erase takes everything about a person out of the database except their pseudonym, under which agents and
// reviews go on naming somebody without a name. It returns the time of the cut-off, or nil when there is
// nobody. The caller proves it in the same transaction, which takes less time than the list of revocations
// stays behind (see margin).
func Erase(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (*time.Time, error) {
	// Whoever changes somebody locks that row first and then the one of the manager; so does this.
	if _, err := tx.Exec(ctx, dropManager, string(person)); err != nil {
		return nil, err
	}
	cut, err := one(ctx, tx, pgx.RowTo[time.Time], erasePerson, string(person))
	if err != nil || cut == nil {
		return nil, err
	}
	for _, statement := range []string{leaveGroups, dropSignedIn} {
		if _, err := tx.Exec(ctx, statement, string(person)); err != nil {
			return nil, err
		}
	}
	if _, err := once.Erase(ctx, tx, person); err != nil {
		return nil, err
	}
	return cut, saveCutOff(ctx, tx, directory.CutOff{Kind: "principal", ID: string(person), RevokedBefore: *cut})
}
