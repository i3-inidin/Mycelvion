// Agents in the database (K02 LLD 3.2 and part 5).

package postgres

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/refusal"
)

// The statements about agents.
const (
	agentColumns = `pseudonym, area, name, owner, responsible, autonomy_ceiling, max_runtime, allowed_scopes,
  coalesce(admission_ref, ''), state, qualification_due, oversight_due, revoked_before, revision,
  evidence_sequence, evidence_hash`

	agentByID = "SELECT " + agentColumns + " FROM agent_definition WHERE pseudonym = $1"
	lockAgent = agentByID + " FOR UPDATE"

	// agentStanding also says whether the people who answer for the agent are there.
	agentStanding = "SELECT " + agentColumns + `,
  EXISTS (SELECT FROM person p WHERE p.pseudonym = a.owner AND p.state = 'active' AND a.area = ANY (p.areas)),
  EXISTS (SELECT FROM person p WHERE p.pseudonym = a.responsible AND p.state = 'active' AND a.area = ANY (p.areas)),
  clock_timestamp()
FROM agent_definition a WHERE pseudonym = $1`

	agentsFor = "SELECT " + agentColumns + ` FROM agent_definition
WHERE area = $1 AND ($2::text = '' OR state = $2)
  AND ($3::text = '' OR state = 'active' OR owner = $3 OR responsible = $3)
  AND pseudonym > $4::text COLLATE "C"
ORDER BY pseudonym LIMIT $5`

	agentsHidden = `SELECT EXISTS (SELECT FROM agent_definition
WHERE area = $1 AND ($2::text = '' OR state = $2) AND state <> 'active' AND owner <> $3 AND responsible <> $3)`

	insertAgent = `INSERT INTO agent_definition (pseudonym, area, name, owner, responsible, autonomy_ceiling,
  max_runtime, allowed_scopes, admission_ref, state, qualification_due, oversight_due, revoked_before, revision)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, nullif($9::text, ''), $10, $11, $12,
  CASE WHEN $13 THEN ` + cutOffTime + ` END, 1)
RETURNING revision, revoked_before`

	// The area of an agent never changes.
	updateAgent = `UPDATE agent_definition SET name = $3, owner = $4, responsible = $5, autonomy_ceiling = $6,
  max_runtime = $7, allowed_scopes = $8, admission_ref = nullif($9::text, ''), state = $10,
  qualification_due = $11, oversight_due = $12,
  revoked_before = CASE WHEN $13 THEN ` + cutOffTime + ` ELSE revoked_before END,
  revision = revision + 1, updated = now()
WHERE pseudonym = $1 AND area = $2
RETURNING revision, revoked_before`

	proveAgent = "UPDATE agent_definition SET evidence_sequence = $2, evidence_hash = $3 WHERE pseudonym = $1"

	insertReview = `INSERT INTO oversight_review
  (id, agent, reviewer, kind, result, next_due, time, evidence_sequence, evidence_hash)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`

	activePerson = `SELECT pseudonym FROM person
WHERE pseudonym = $1 AND state = 'active' AND $2 = ANY (areas) FOR SHARE`
)

// Agents reads the agents. It implements agents.Records.
type Agents struct{ store *store.Store }

// NewAgents returns the agents in a database.
func NewAgents(database *store.Store) *Agents { return &Agents{store: database} }

// Agent implements agents.Records.
func (a *Agents) Agent(ctx context.Context, id wire.Pseudonym) (*agents.Standing, error) {
	var found *agents.Standing
	err := a.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = one(ctx, tx, standingOf, agentStanding, string(id))
		return err
	})
	return found, err
}

// Agents implements agents.Records.
func (a *Agents) Agents(ctx context.Context, filter agents.Filter) ([]agents.Definition, error) {
	var found []agents.Definition
	err := a.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, agentOf, agentsFor, string(filter.Area), string(filter.State),
			string(filter.Reader), string(filter.After), filter.Limit)
		return err
	})
	return found, err
}

// Hidden implements agents.Records.
func (a *Agents) Hidden(ctx context.Context, filter agents.Filter) (hidden bool, err error) {
	err = a.store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, agentsHidden, string(filter.Area), string(filter.State), string(filter.Reader)).
			Scan(&hidden)
	})
	return hidden, err
}

// agentRow takes an agent from a row.
type agentRow struct {
	agents.Definition
	seconds            int64
	qualification      time.Time
	oversight, revoked *time.Time
}

// read reads the columns of an agent, and what else the row has.
func (r *agentRow) read(row pgx.CollectableRow, more ...any) (agents.Definition, error) {
	err := row.Scan(append([]any{
		&r.ID, &r.Area, &r.Name, &r.Owner, &r.Responsible, &r.Ceiling, &r.seconds, &r.Scopes, &r.Entry,
		&r.State, &r.qualification, &r.oversight, &r.revoked, &r.Revision, &r.Evidence.Sequence, &r.Evidence.Hash,
	}, more...)...)
	r.MaxRuntime = wire.Duration(time.Duration(r.seconds) * time.Second)
	r.Qualification = wire.At(r.qualification)
	if r.oversight != nil {
		r.Oversight = wire.At(*r.oversight)
	}
	if r.revoked != nil {
		r.RevokedBefore = wire.At(*r.revoked)
	}
	return r.Definition, err
}

// agentOf reads an agent from its row.
func agentOf(row pgx.CollectableRow) (agents.Definition, error) {
	var found agentRow
	return found.read(row)
}

// standingOf reads an agent with whether the people who answer for it are there.
func standingOf(row pgx.CollectableRow) (agents.Standing, error) {
	var agent agentRow
	var found agents.Standing
	definition, err := agent.read(row, &found.OwnerActive, &found.ResponsibleActive, &found.AsOf)
	found.Definition = definition
	return found, err
}

// Agent implements agents.Book.
func (b *book) Agent(ctx context.Context, id wire.Pseudonym) (*agents.Definition, error) {
	return one(ctx, b.tx, agentOf, lockAgent, string(id))
}

// Active implements agents.Book.
func (b *book) Active(ctx context.Context, person wire.Pseudonym, area wire.Area) (bool, error) {
	found, err := one(ctx, b.tx, pgx.RowTo[string], activePerson, string(person), string(area))
	return found != nil, err
}

// Save implements agents.Book.
func (b *book) Save(
	ctx context.Context, agent agents.Definition, happened ...agents.Event,
) (agents.Definition, []wire.EvidenceRef, error) {
	cut := slices.ContainsFunc(happened, agents.Event.CutsOff)
	if err := b.write(ctx, &agent, cut); err != nil {
		return agents.Definition{}, nil, err
	}
	proofs := make([]wire.EvidenceRef, len(happened))
	for index, event := range happened {
		record, err := journal.OfAgent(agent, event)
		if err != nil {
			return agents.Definition{}, nil, err
		}
		if proofs[index], err = b.journal.Prove(ctx, b.tx, record); err != nil {
			return agents.Definition{}, nil, err
		}
		agent.Evidence = proofs[index]
	}
	_, err := b.tx.Exec(ctx, proveAgent, string(agent.ID), agent.Evidence.Sequence, string(agent.Evidence.Hash))
	if err == nil && agent.State == agents.Retired {
		err = b.endOf(ctx, agent.ID)
	}
	return agent, proofs, err
}

// write writes the row of an agent and completes what only the database knows. The tokens that the agent
// has are worth nothing any more when it is cut off.
func (b *book) write(ctx context.Context, agent *agents.Definition, cut bool) error {
	statement := updateAgent
	if agent.Revision == 0 {
		statement = insertAgent
	}
	var oversight, revoked *time.Time
	if !agent.Oversight.IsZero() {
		oversight = &agent.Oversight.Time
	}
	err := b.tx.QueryRow(ctx, statement, string(agent.ID), string(agent.Area), agent.Name, string(agent.Owner),
		string(agent.Responsible), string(agent.Ceiling), int64(time.Duration(agent.MaxRuntime)/time.Second),
		agent.Scopes, string(agent.Entry), string(agent.State), agent.Qualification.Time, oversight, cut,
	).Scan(&agent.Revision, &revoked)
	if store.Repeats(err, "agent_name") {
		return refusal.New(refusal.Known, "another agent of the area has this name")
	}
	if err != nil {
		return err
	}
	if revoked != nil {
		agent.RevokedBefore = wire.At(*revoked)
	}
	if !cut {
		return nil
	}
	return saveCutOff(ctx, b.tx, directory.CutOff{Kind: "agent", ID: string(agent.ID), RevokedBefore: *revoked})
}

// AddReview implements agents.Book.
func (b *book) AddReview(ctx context.Context, review agents.Review) error {
	var due *time.Time
	if !review.Due.IsZero() {
		due = &review.Due.Time
	}
	_, err := b.tx.Exec(ctx, insertReview, string(review.ID), string(review.Agent), string(review.Reviewer),
		string(review.Kind), string(review.Result), due, review.Time.Time,
		review.Evidence.Sequence, string(review.Evidence.Hash))
	return err
}
