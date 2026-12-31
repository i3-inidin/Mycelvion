// Package postgres keeps the policy sets of areas in the unit's own database (K03 LLD 5.2).
package postgres

import (
	"context"
	"embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/once"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

//go:embed migrations/*.sql
var migrations embed.FS

// The queries for versions. Those that only list versions leave their content empty.
const (
	columns = `SELECT set_name, area, number, hash, based_on, co_determination, proposed_by, state, approved_by,
  justification, changed, evidence, signature, `
	tables = " FROM policy_version JOIN policy_set ON name = set_name WHERE "

	inArea  = columns + "''" + tables + "area = $1 ORDER BY set_name, number DESC"
	ofSet   = columns + "''" + tables + "set_name = $1 ORDER BY number DESC"
	inForce = columns + "content" + tables + "area = $1 AND state = 'active' ORDER BY set_name"
	single  = columns + "content" + tables + "set_name = $1 AND number = $2"
)

// The statements of a step.
const (
	// claim lets one transaction at a time change a set, also one that does not exist yet.
	claim = "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))"

	insertSet     = "INSERT INTO policy_set (name, area) VALUES ($1, $2) ON CONFLICT (name) DO NOTHING"
	insertVersion = `INSERT INTO policy_version (set_name, number, hash, based_on, co_determination, content,
  proposed_by, state, approved_by, justification, changed, evidence)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`
	updateVersion = `UPDATE policy_version
SET state = $3, approved_by = $4, justification = $5, changed = $6, evidence = $7, signature = $8
WHERE set_name = $1 AND number = $2`
	supersede = `UPDATE policy_version SET state = 'superseded', changed = $2, evidence = $3
WHERE set_name = $1 AND state = 'active'`
)

// Announcer says what others have to hear about a step.
type Announcer interface {
	Message(step lifecycle.Step) (outbox.Message, error)
}

// Policies keeps the versions of policy sets, and what the instances of the unit say about them. It
// implements lifecycle.Store, rollout.Store and shadow.Store.
type Policies struct {
	store     *store.Store
	catalogue *problem.Catalogue
	announcer Announcer
}

// transaction is the key under which a context carries the transaction of a request.
type transaction struct{}

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

// Open connects the unit with its database and brings the schema to this version. Decisions go on
// while the database does not answer, so the unit stays ready then (K03 LLD 9).
func Open(ctx context.Context, base *unit.Base) (*store.Store, error) {
	steps, err := Migrations()
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	return store.Open(ctx, base, steps, "", store.Dispensable)
}

// NewPolicies returns the policy sets in a database. The catalogue is that of the component.
func NewPolicies(database *store.Store, catalogue *problem.Catalogue, announcer Announcer) *Policies {
	return &Policies{store: database, catalogue: catalogue, announcer: announcer}
}

// Once carries out a request with an Idempotency-Key one time; a repeat gets the first answer. What
// the work changes, its answer and the key are one transaction.
func (p *Policies) Once(
	ctx context.Context, request *server.Request, work func(ctx context.Context) (*server.Answer, error),
) (*server.Answer, error) {
	var answer *server.Answer
	err := p.write(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		answer, err = once.Do(ctx, tx, p.catalogue, request, func() (*server.Answer, error) { return work(ctx) })
		return err
	})
	if err != nil {
		return nil, err
	}
	return answer, nil
}

// InArea implements lifecycle.Store.
func (p *Policies) InArea(ctx context.Context, area wire.Area) ([]lifecycle.Version, error) {
	return p.read(ctx, inArea, string(area))
}

// Active implements lifecycle.Store.
func (p *Policies) Active(ctx context.Context, area wire.Area) ([]lifecycle.Version, error) {
	return p.read(ctx, inForce, string(area))
}

// Find implements lifecycle.Store.
func (p *Policies) Find(ctx context.Context, set string, number int) (*lifecycle.Version, error) {
	found, err := p.read(ctx, single, set, number)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// Change implements lifecycle.Store. The step and what others hear about it are one transaction. They
// hear of changed rules only when every instance decides with them.
func (p *Policies) Change(
	ctx context.Context, set string,
	decide func(ctx context.Context, known []lifecycle.Version) (lifecycle.Step, error),
) error {
	return p.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, claim, set); err != nil {
			return err
		}
		known, err := p.read(ctx, ofSet, set)
		if err != nil {
			return err
		}
		step, err := decide(ctx, known)
		if err != nil {
			return err
		}
		if err := save(ctx, tx, step); err != nil {
			return err
		}
		message, err := p.announcer.Message(step)
		if err != nil {
			return err
		}
		if !step.Change.Switches() {
			return outbox.Put(ctx, tx, message)
		}
		_, err = tx.Exec(ctx, hold, string(message.ID), message.Kind, message.Content)
		return err
	})
}

// write runs work in the transaction of the request, or in one of its own. The context of the work
// carries the transaction, so nothing inside it waits for a second connection.
func (p *Policies) write(ctx context.Context, work func(ctx context.Context, tx pgx.Tx) error) error {
	if tx, inside := ctx.Value(transaction{}).(pgx.Tx); inside {
		return work(ctx, tx)
	}
	return p.store.Write(ctx, func(tx pgx.Tx) error {
		return work(context.WithValue(ctx, transaction{}, tx), tx)
	})
}

// read returns the versions a query finds. Inside a transaction it sees what that has changed.
func (p *Policies) read(ctx context.Context, query string, arguments ...any) ([]lifecycle.Version, error) {
	var found []lifecycle.Version
	collect := func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, query, arguments...)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, version)
		return err
	}
	var err error
	if tx, inside := ctx.Value(transaction{}).(pgx.Tx); inside {
		err = collect(tx)
	} else {
		err = p.store.Read(ctx, collect)
	}
	return found, err
}

// version reads a row of the queries above.
func version(row pgx.CollectableRow) (lifecycle.Version, error) {
	found := lifecycle.Version{Tier: policy.Area}
	var changed time.Time
	var justification, evidence, signature, content string
	err := row.Scan(&found.Set, &found.Area, &found.Number, &found.Hash, &found.BasedOn, &found.CoDetermination,
		&found.ProposedBy, &found.State, &found.ApprovedBy, &justification, &changed, &evidence, &signature, &content)
	if err != nil {
		return found, err
	}
	found.Changed = wire.At(changed)
	if signature != "" {
		found.Signature = jsontext.Value(signature)
	}
	if found.Evidence, err = wire.ParseEvidenceRef(evidence); err != nil {
		return found, err
	}
	if err = json.Unmarshal([]byte(justification), &found.Justification); err != nil {
		return found, err
	}
	if content != "" {
		err = json.Unmarshal([]byte(content), &found.Content)
	}
	return found, err
}

// save keeps a step: a new version, or what has happened to one.
func save(ctx context.Context, tx pgx.Tx, step lifecycle.Step) error {
	next := step.Version
	justification, err := json.Marshal(next.Justification)
	if err != nil {
		return fmt.Errorf("justification of a version: %w", err)
	}
	if step.Change.Switches() {
		if _, err := tx.Exec(ctx, supersede, next.Set, next.Changed.Time, next.Evidence.Form()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, switched); err != nil {
			return err
		}
	}
	if step.Change == lifecycle.ToShadow {
		if _, err := tx.Exec(ctx, observe, next.Set, next.Number, next.Changed.Time); err != nil {
			return err
		}
	}
	if step.Change != lifecycle.ToPropose {
		_, err := tx.Exec(ctx, updateVersion, next.Set, next.Number, string(next.State), string(next.ApprovedBy),
			string(justification), next.Changed.Time, next.Evidence.Form(), string(next.Signature))
		return err
	}
	content, err := json.Marshal(next.Content)
	if err != nil {
		return fmt.Errorf("content of a version: %w", err)
	}
	if _, err := tx.Exec(ctx, insertSet, next.Set, string(next.Area)); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, insertVersion, next.Set, next.Number, string(next.Hash), next.BasedOn,
		next.CoDetermination, string(content), string(next.ProposedBy), string(next.State), string(next.ApprovedBy),
		string(justification), next.Changed.Time, next.Evidence.Form())
	return err
}
