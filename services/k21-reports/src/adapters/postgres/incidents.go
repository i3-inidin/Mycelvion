// Signals and incidents in the database.

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// The statements about signals and incidents.
const (
	lockGroup   = "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))"
	knownSignal = "SELECT EXISTS (SELECT 1 FROM signal WHERE id = $1)"
	anyRule     = "SELECT EXISTS (SELECT 1 FROM rule)"
	rulesFor    = "SELECT " + ruleColumns + " FROM rule WHERE kind = $1 AND state <> 'retired' ORDER BY id"

	earlierSignals = `SELECT s.time FROM signal s JOIN incident i ON i.id = s.incident
WHERE s.group_key = $1 AND s.time >= $2 AND i.content ->> 'resolution' IS DISTINCT FROM 'false_positive'
ORDER BY s.time DESC LIMIT $3`

	incidentParts = `SELECT i.content,
  (SELECT coalesce(jsonb_agg(c.content ORDER BY c.id), '[]') FROM consequence c WHERE c.incident = i.id),
  (SELECT coalesce(jsonb_agg(r.rule ORDER BY r.rule), '[]') FROM incident_rule r
    WHERE r.incident = i.id AND NOT r.active),
  (SELECT p.reference FROM proof p WHERE p.incident = i.id)
FROM incident i`
	newestIncident = incidentParts + " WHERE i.group_key = $1 ORDER BY i.id DESC LIMIT 1"
	oneIncident    = incidentParts + " WHERE i.id = $1"
	groupOf        = "SELECT group_key FROM incident WHERE id = $1"

	incidentBehind     = incidentParts + " JOIN consequence of ON of.incident = i.id WHERE of.id = $1"
	incidentBehindHalt = incidentParts +
		" JOIN consequence of ON of.incident = i.id WHERE of.content ->> 'halt' = $1"
	incidentsBlocking = `SELECT DISTINCT incident FROM consequence
WHERE content ->> 'entry' = $1 AND state = 'done' ORDER BY incident`

	saveIncident = `INSERT INTO incident (id, group_key, content) VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE SET content = excluded.content`
	changeIncident = "UPDATE incident SET content = $2 WHERE id = $1"
	saveSignal     = `INSERT INTO signal (id, incident, group_key, time, content, reporter)
VALUES ($1, $2, $3, $4, $5, nullif($6, ''))`
	saveConsequence = `INSERT INTO consequence (id, incident, content) VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE SET content = excluded.content`
	saveRules = `INSERT INTO incident_rule (incident, rule, active) SELECT $1, unnest($2::text[]), $3
ON CONFLICT DO NOTHING`
)

var errNoRules = errors.New("no rules are in force yet")

// Within implements desk.Keeper.
func (r *Records) Within(ctx context.Context, work func(ledger desk.Ledger) error) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error { return work(&ledger{tx: tx, journal: r.journal}) })
}

// ledger is the database inside of the change for one signal. It implements desk.Ledger.
type ledger struct {
	tx      pgx.Tx
	journal *journal.Journal
}

// Lock implements desk.Ledger.
func (l *ledger) Lock(ctx context.Context, group string) error {
	_, err := l.tx.Exec(ctx, lockGroup, group)
	return err
}

// Known implements desk.Ledger.
func (l *ledger) Known(ctx context.Context, signal wire.ID) (known bool, err error) {
	err = l.tx.QueryRow(ctx, knownSignal, string(signal)).Scan(&known)
	return known, err
}

// RulesFor implements desk.Ledger.
func (l *ledger) RulesFor(ctx context.Context, kind signals.Kind) ([]rules.InForce, error) {
	found, err := all(ctx, l.tx, ruleOf, rulesFor, string(kind))
	if err != nil || len(found) > 0 {
		return found, err
	}
	var some bool
	if err := l.tx.QueryRow(ctx, anyRule).Scan(&some); err != nil {
		return nil, err
	}
	if !some {
		return nil, errNoRules
	}
	return nil, nil
}

// Earlier implements desk.Ledger.
func (l *ledger) Earlier(ctx context.Context, group string, since time.Time, count int) ([]time.Time, error) {
	return all(ctx, l.tx, pgx.RowTo[time.Time], earlierSignals, group, since, count)
}

// Newest implements desk.Ledger.
func (l *ledger) Newest(ctx context.Context, group string) (*incidents.Incident, error) {
	return one(ctx, l.tx, incidentOf, newestIncident, group)
}

// Incident implements desk.Ledger.
func (l *ledger) Incident(ctx context.Context, id wire.ID) (*incidents.Incident, error) {
	return one(ctx, l.tx, incidentOf, oneIncident, string(id))
}

// Behind implements desk.Ledger.
func (l *ledger) Behind(ctx context.Context, consequence wire.ID) (*incidents.Incident, error) {
	return one(ctx, l.tx, incidentOf, incidentBehind, string(consequence))
}

// BehindHalt implements desk.Ledger.
func (l *ledger) BehindHalt(ctx context.Context, halt wire.ID) (*incidents.Incident, error) {
	return one(ctx, l.tx, incidentOf, incidentBehindHalt, string(halt))
}

// Blocking implements desk.Ledger.
func (l *ledger) Blocking(ctx context.Context, entry wire.ID) ([]wire.ID, error) {
	return all(ctx, l.tx, pgx.RowTo[wire.ID], incidentsBlocking, string(entry))
}

// Hold implements desk.Ledger. What it reads after the lock is what every change before has left.
func (l *ledger) Hold(ctx context.Context, id wire.ID) (*incidents.Incident, error) {
	group, err := one(ctx, l.tx, pgx.RowTo[string], groupOf, string(id))
	if err != nil || group == nil {
		return nil, err
	}
	if err := l.Lock(ctx, *group); err != nil {
		return nil, err
	}
	return l.Incident(ctx, id)
}

// incidentOf reads an incident with its parts from its row.
func incidentOf(row pgx.CollectableRow) (incidents.Incident, error) {
	var found incidents.Incident
	var content, consequences, watching, reference []byte
	if err := row.Scan(&content, &consequences, &watching, &reference); err != nil {
		return found, err
	}
	err := errors.Join(json.Unmarshal(content, &found), json.Unmarshal(consequences, &found.Consequences),
		json.Unmarshal(watching, &found.Watching))
	if err == nil && reference != nil {
		err = json.Unmarshal(reference, &found.Evidence)
	}
	if err != nil {
		return found, fmt.Errorf("incident %s: %w", found.ID, err)
	}
	return found, nil
}

// Save implements desk.Ledger.
func (l *ledger) Save(ctx context.Context, step desk.Step) error {
	id, group := string(step.Incident.ID), step.Signal.Group()
	incident, err := contentOf(step.Incident)
	if err != nil {
		return err
	}
	signal, err := json.Marshal(step.Signal)
	if err != nil {
		return fmt.Errorf("signal %s: %w", step.Signal.ID, err)
	}
	if _, err := l.tx.Exec(ctx, saveIncident, id, group, incident); err != nil {
		return err
	}
	_, err = l.tx.Exec(ctx, saveSignal, string(step.Signal.ID), id, group, step.Signal.Time.Time, signal,
		string(step.Signal.Reporter))
	if err != nil {
		return err
	}
	if _, err := l.tx.Exec(ctx, saveRules, id, step.Outcome.Applied, true); err != nil {
		return err
	}
	if _, err := l.tx.Exec(ctx, saveRules, id, step.Outcome.Watching, false); err != nil {
		return err
	}
	return l.follow(ctx, step.Incident, step.Changes)
}

// Change implements desk.Ledger.
func (l *ledger) Change(ctx context.Context, incident incidents.Incident, changes []incidents.Change) error {
	content, err := contentOf(incident)
	if err != nil {
		return err
	}
	if _, err := l.tx.Exec(ctx, changeIncident, string(incident.ID), content); err != nil {
		return err
	}
	return l.follow(ctx, incident, changes)
}

// contentOf returns what an incident itself says; its parts have tables of their own.
func contentOf(incident incidents.Incident) ([]byte, error) {
	incident.Consequences, incident.Watching, incident.Evidence = nil, nil, nil
	content, err := json.Marshal(incident)
	if err != nil {
		return nil, fmt.Errorf("incident %s: %w", incident.ID, err)
	}
	return content, nil
}

// Keep implements desk.Ledger.
func (l *ledger) Keep(ctx context.Context, incident wire.ID, taken incidents.Taken) error {
	content, err := json.Marshal(taken)
	if err != nil {
		return fmt.Errorf("consequence %s: %w", taken.ID, err)
	}
	_, err = l.tx.Exec(ctx, saveConsequence, string(taken.ID), string(incident), content)
	return err
}

// follow keeps the consequences that are new or have gone on, and gives every change to the journal.
func (l *ledger) follow(ctx context.Context, incident incidents.Incident, changes []incidents.Change) error {
	for _, each := range changes {
		if each.What == incidents.HadConsequence {
			if err := l.Keep(ctx, incident.ID, each.Taken); err != nil {
				return err
			}
		}
		if err := l.journal.Changed(ctx, l.tx, incident, each); err != nil {
			return err
		}
	}
	return nil
}
