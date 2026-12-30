// Admissions in the database.

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// The statements about admissions. What can never change is not among what an update writes.
const (
	admissionColumns = `id, entry, major, minor, patch, area, limits, valid_until, state, hash,
  requested_by, requested, reviewer, decided, inherited_from, reason, incident, changed`

	// What K08 has found belongs to the incident that blocks the admission now.
	admissions = "SELECT " + admissionColumns + `, evidence_sequence, evidence_hash, version.created_by,
  version.origin, run, result, reported
FROM admission JOIN version USING (entry, major, minor, patch)
LEFT JOIN revalidation ON state = 'revalidation' AND revalidation.admission = admission.id AND cause = incident`
	admissionByID  = admissions + " WHERE id = $1"
	entryOfOne     = "SELECT entry FROM admission WHERE id = $1"
	openAdmissions = admissions + `
WHERE entry = $1 AND state IN ('proposed', 'admitted', 'suspended', 'revalidation')
ORDER BY id`
	admissionsAfter = admissions + `
WHERE area = $1 AND id > $2::text COLLATE "C" AND ($3::text = '' OR entry = $3) AND ($4::text = '' OR state = $4)
ORDER BY id LIMIT $5`

	saveAdmission = "INSERT INTO admission (" + admissionColumns + `)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
ON CONFLICT (id) DO UPDATE SET limits = excluded.limits, valid_until = excluded.valid_until,
  state = excluded.state, reviewer = excluded.reviewer, decided = excluded.decided,
  reason = excluded.reason, incident = excluded.incident, changed = excluded.changed`
	proveAdmission = "UPDATE admission SET evidence_sequence = $2, evidence_hash = $3 WHERE id = $1"
)

// admissionOf reads an admission from its row, without its entry.
func admissionOf(row pgx.CollectableRow) (registry.Admission, error) {
	var found registry.Admission
	var limits string
	var until, requested, changed time.Time
	var decided, reported *time.Time
	var run, result *string
	err := row.Scan(&found.ID, &found.Entry, &found.Number.Major, &found.Number.Minor, &found.Number.Patch,
		&found.Area, &limits, &until, &found.State, &found.Hash, &found.RequestedBy, &requested, &found.Reviewer,
		&decided, &found.InheritedFrom, &found.Reason, &found.Incident, &changed,
		&found.Evidence.Sequence, &found.Evidence.Hash, &found.Author, &found.Origin, &run, &result, &reported)
	if err != nil {
		return registry.Admission{}, err
	}
	found.Until, found.Requested, found.Changed = registry.DayOf(until), wire.At(requested), wire.At(changed)
	if decided != nil {
		found.Decided = wire.At(*decided)
	}
	if reported != nil {
		found.Revalidation = &registry.Retest{
			Run: wire.ID(*run), Result: *result, Reported: wire.At(*reported),
		}
	}
	if err := json.Unmarshal([]byte(limits), &found.Limits); err != nil {
		return registry.Admission{}, fmt.Errorf("limits of admission %s: %w", found.ID, err)
	}
	return found, nil
}

// Admission implements registry.Records.
func (r *Registry) Admission(ctx context.Context, id wire.ID) (*registry.Admission, error) {
	var found *registry.Admission
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		if found, err = one(ctx, tx, admissionOf, admissionByID, string(id)); err != nil || found == nil {
			return err
		}
		about, err := one(ctx, tx, entryOf, entryByID, string(found.Entry))
		if err == nil {
			found.About = *about
		}
		return err
	})
	return found, err
}

// Admissions implements registry.Records.
func (r *Registry) Admissions(
	ctx context.Context, filter registry.AdmissionFilter,
) ([]registry.Admission, error) {
	var found []registry.Admission
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, admissionOf, admissionsAfter, string(filter.Area), string(filter.After),
			string(filter.Entry), string(filter.State), filter.Limit)
		if err != nil {
			return err
		}
		return connect(ctx, tx, found)
	})
	return found, err
}

// connect gives admissions their entries.
func connect(ctx context.Context, tx pgx.Tx, admissions []registry.Admission) error {
	if len(admissions) == 0 {
		return nil
	}
	ids := make([]string, len(admissions))
	for index, admission := range admissions {
		ids[index] = string(admission.Entry)
	}
	entries, err := all(ctx, tx, entryOf, entriesByID, ids)
	if err != nil {
		return err
	}
	known := make(map[wire.ID]registry.Entry, len(entries))
	for _, entry := range entries {
		known[entry.ID] = entry
	}
	for index := range admissions {
		admissions[index].About = known[admissions[index].Entry]
	}
	return nil
}

// Admission implements registry.Book.
func (b *book) Admission(ctx context.Context, id wire.ID) (*registry.Admission, error) {
	// The entry of an admission never changes, so it can be read before anything is locked.
	owner, err := one(ctx, b.tx, pgx.RowTo[string], entryOfOne, string(id))
	if err != nil || owner == nil {
		return nil, err
	}
	about, err := b.Entry(ctx, wire.ID(*owner))
	if err != nil {
		return nil, err
	}
	found, err := one(ctx, b.tx, admissionOf, admissionByID, string(id))
	if err != nil {
		return nil, err
	}
	found.About = *about
	return found, nil
}

// Open implements registry.Book.
func (b *book) Open(ctx context.Context, entry wire.ID) ([]registry.Admission, error) {
	found, err := all(ctx, b.tx, admissionOf, openAdmissions, string(entry))
	if err != nil {
		return nil, err
	}
	return found, connect(ctx, b.tx, found)
}

// SaveAdmission implements registry.Book.
func (b *book) SaveAdmission(
	ctx context.Context, happened registry.Event, admission registry.Admission,
) (registry.Admission, error) {
	limits, err := wire.Canonical(admission.Limits)
	if err != nil {
		return registry.Admission{}, fmt.Errorf("limits of admission %s: %w", admission.ID, err)
	}
	var decided *time.Time
	if !admission.Decided.IsZero() {
		decided = &admission.Decided.Time
	}
	number := admission.Number
	_, err = b.tx.Exec(ctx, saveAdmission, string(admission.ID), string(admission.Entry), number.Major,
		number.Minor, number.Patch, string(admission.Area), string(limits), admission.Until.String(),
		string(admission.State), string(admission.Hash), string(admission.RequestedBy), admission.Requested.Time,
		string(admission.Reviewer), decided, string(admission.InheritedFrom), admission.Reason,
		string(admission.Incident), admission.Changed.Time)
	if store.Repeats(err, "admission_proposed") {
		return registry.Admission{}, registry.Pending()
	}
	if err != nil {
		return registry.Admission{}, err
	}
	admission.Evidence, err = b.journal.Admission(ctx, b.tx, happened, admission)
	if err != nil {
		return registry.Admission{}, err
	}
	_, err = b.tx.Exec(ctx, proveAdmission, string(admission.ID), admission.Evidence.Sequence,
		string(admission.Evidence.Hash))
	return admission, err
}
