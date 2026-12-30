// Run records and the feedback about them.

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/runs"
)

const (
	recordSent = "SELECT area, year, content, evidence FROM record WHERE sender = $1 AND request = $2"
	ratingSent = "SELECT content, evidence FROM feedback WHERE record = $1 AND request = $2"
	knowsHash  = "SELECT true FROM holder WHERE area = $1 AND year = $2 AND hash = $3"

	insertHolder = `INSERT INTO holder (area, year, hash, pseudonym) VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING`
	insertRecord = `INSERT INTO record (id, recorded, sender, area, year, task, route, ending, sources,
  tool_versions, parts, objects, entries_used, personal, principal, agent, run, request, content, evidence)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::text[]::uuid[], $13::text[]::uuid[], $14, $15, $16,
  $17, $18, $19, $20) ON CONFLICT ON CONSTRAINT record_once DO NOTHING`

	// recordOfRun finds what a component has recorded of a run in an area; of several, the last one.
	recordOfRun = `SELECT id::text, area, year, principal FROM record
WHERE run = $1 AND sender = $2 AND area = $3 AND principal IS NOT NULL ORDER BY recorded DESC, id DESC LIMIT 1`
	lockRecord   = "SELECT true FROM record WHERE id = $1 AND principal IS NOT NULL FOR UPDATE"
	insertRating = `INSERT INTO feedback (record, given, latest, class, answer, correction, entries_used,
  request, content, evidence)
VALUES ($1, $2, true, $3, nullif($4, '')::uuid, $5, $6::text[]::uuid[], $7, $8, $9)
ON CONFLICT ON CONSTRAINT feedback_once DO NOTHING`
	replaceRating = `UPDATE feedback SET latest = false, correction = NULL
WHERE record = $1 AND latest AND NOT EXISTS (SELECT 1 FROM feedback WHERE record = $1 AND request = $2)`
)

// Sent returns what a component has recorded with a key, with the period in which it did, and false
// when it has recorded nothing with it.
func (s *Store) Sent(ctx context.Context, sender, request string) (runs.Kept, bool, error) {
	kept := runs.Kept{Sender: sender, Sent: runs.Sent{Request: request}}
	var evidence string
	found, err := s.one(ctx, recordSent, []any{sender, request},
		&kept.Period.Area, &kept.Period.Year, &kept.Content, &evidence)
	if found {
		kept.Evidence, err = wire.ParseEvidenceRef(evidence)
	}
	return kept, found, err
}

// Knows reports whether there is a pseudonym for a hash.
func (s *Store) Knows(ctx context.Context, period people.Period, hash people.Hash) (bool, error) {
	var known bool
	return s.one(ctx, knowsHash, []any{string(period.Area), period.Year, []byte(hash)}, &known)
}

// Add keeps a record, together with the sealed pseudonym of its principal when that is new. It returns
// false and keeps nothing when the component has recorded something with the same key before.
func (s *Store) Add(ctx context.Context, record runs.Kept, pseudonym *keys.Sealed) (added bool, err error) {
	area, year, principal := string(record.Period.Area), record.Period.Year, []byte(record.Principal)
	err = s.database.Write(ctx, func(tx pgx.Tx) error {
		if pseudonym != nil {
			if _, err := tx.Exec(ctx, insertHolder, area, year, principal, *pseudonym); err != nil {
				return err
			}
		}
		done, err := tx.Exec(ctx, insertRecord, string(record.ID), record.Recorded, record.Sender, area, year,
			record.Task, record.Route, record.Ending(), record.Sources(), record.ToolVersions, record.Parts,
			texts(record.Objects()), texts(record.EntriesUsed), record.Personal, principal, string(record.Agent),
			string(record.Run), record.Request, record.Content, record.Evidence.Form())
		added = err == nil && done.RowsAffected() == 1
		return err
	})
	return added, err
}

// Of returns what a component has recorded of a run in an area, as far as it is needed to add to it,
// and false when it has recorded nothing.
func (s *Store) Of(ctx context.Context, run wire.ID, sender string, area wire.Area) (runs.Kept, bool, error) {
	kept := runs.Kept{Sender: sender, Record: runs.Record{Run: run}}
	found, err := s.one(ctx, recordOfRun, []any{string(run), sender, string(area)},
		&kept.ID, &kept.Period.Area, &kept.Period.Year, &kept.Principal)
	return kept, found, err
}

// Rated returns the feedback that came for a record with a key, and false when there is none.
func (s *Store) Rated(ctx context.Context, record wire.ID, request string) (runs.Sent, bool, error) {
	sent := runs.Sent{Request: request}
	var evidence string
	found, err := s.one(ctx, ratingSent, []any{string(record), request}, &sent.Content, &evidence)
	if found {
		sent.Evidence, err = wire.ParseEvidenceRef(evidence)
	}
	return sent, found, err
}

// Rate adds feedback to a record; it replaces an earlier one. It returns false and changes nothing when
// the same feedback is there already, or when the record is gone or no longer belongs to anybody.
func (s *Store) Rate(ctx context.Context, record wire.ID, rating runs.Rating) (added bool, err error) {
	err = s.database.Write(ctx, func(tx pgx.Tx) error {
		found, err := tx.Exec(ctx, lockRecord, string(record))
		if err != nil || found.RowsAffected() == 0 {
			return err
		}
		if _, err := tx.Exec(ctx, replaceRating, string(record), rating.Request); err != nil {
			return err
		}
		done, err := tx.Exec(ctx, insertRating, string(record), rating.Given, rating.Class, string(rating.Answer),
			rating.Correction, texts(rating.EntriesUsed), rating.Request, rating.Content, rating.Evidence.Form())
		added = err == nil && done.RowsAffected() == 1
		return err
	})
	return added, err
}

// texts returns identifiers as the database takes them. The list is never null there.
func texts(ids []wire.ID) []string {
	list := make([]string, len(ids))
	for index, id := range ids {
		list[index] = string(id)
	}
	return list
}
