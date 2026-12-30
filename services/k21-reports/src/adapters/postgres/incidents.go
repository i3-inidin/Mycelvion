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

	saveIncident = `INSERT INTO incident (id, group_key, content) VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE SET content = excluded.content`
	saveSignal      = "INSERT INTO signal (id, incident, group_key, time, content) VALUES ($1, $2, $3, $4, $5)"
	saveConsequence = "INSERT INTO consequence (id, incident, content) VALUES ($1, $2, $3)"
	saveRules       = `INSERT INTO incident_rule (incident, rule, active) SELECT $1, unnest($2::text[]), $3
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
	if err := l.keep(ctx, step.Incident, group); err != nil {
		return err
	}
	content, err := json.Marshal(step.Signal)
	if err != nil {
		return fmt.Errorf("signal %s: %w", step.Signal.ID, err)
	}
	_, err = l.tx.Exec(ctx, saveSignal, string(step.Signal.ID), id, group, step.Signal.Time.Time, content)
	if err != nil {
		return err
	}
	if _, err := l.tx.Exec(ctx, saveRules, id, step.Outcome.Applied, true); err != nil {
		return err
	}
	if _, err := l.tx.Exec(ctx, saveRules, id, step.Outcome.Watching, false); err != nil {
		return err
	}
	return l.change(ctx, step.Incident, step.Changes)
}

// keep stores what an incident itself says.
func (l *ledger) keep(ctx context.Context, incident incidents.Incident, group string) error {
	id := string(incident.ID)
	incident.Consequences, incident.Watching, incident.Evidence = nil, nil, nil
	content, err := json.Marshal(incident)
	if err != nil {
		return fmt.Errorf("incident %s: %w", id, err)
	}
	_, err = l.tx.Exec(ctx, saveIncident, id, group, content)
	return err
}

// change adds new consequences, and gives every change to the journal.
func (l *ledger) change(ctx context.Context, incident incidents.Incident, changes []incidents.Change) error {
	for _, each := range changes {
		if each.What == incidents.HadConsequence {
			content, err := json.Marshal(each.Taken)
			if err != nil {
				return fmt.Errorf("consequence %s: %w", each.Taken.ID, err)
			}
			_, err = l.tx.Exec(ctx, saveConsequence, string(each.Taken.ID), string(incident.ID), content)
			if err != nil {
				return err
			}
		}
		if err := l.journal.Changed(ctx, l.tx, incident, each); err != nil {
			return err
		}
	}
	return nil
}
