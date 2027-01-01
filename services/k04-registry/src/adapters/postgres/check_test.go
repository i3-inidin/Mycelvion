// What the check of the components costs the database when the registry is full (K04 LLD 7). PostgreSQL
// counts it, so a machine that is busy with something else changes nothing.

package postgres_test

import (
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

const (
	// checks is how often a question is asked: often enough that PostgreSQL also uses a plan that it keeps.
	checks = 100
	// lookups is how often a check may use an index of a table, and how many rows it may read there. It needs
	// one; PostgreSQL itself looks for the smallest and the largest value when it makes a plan.
	lookups = 5
	// pages is how many pages of the database a check may look at. It needs about ten: of an index and of the
	// table, for the entry, the version and the admission. Each of these tables has hundreds.
	pages = 30
)

// asked are the tables that a check reads.
var asked = []string{"entry", "version", "admission"}

// fill registers twenty thousand models that are admitted. Nothing tidies up behind it, because that reads
// pages as well.
var fill = []string{
	"ALTER TABLE entry SET (autovacuum_enabled = false)",
	"ALTER TABLE version SET (autovacuum_enabled = false)",
	"ALTER TABLE admission SET (autovacuum_enabled = false)",
	`INSERT INTO entry SELECT 'filler-' || n, 'model', 'filler-' || n, 'A model', 'works', '-', '-',
  'answer-question', 'limited', '', 'active', now() FROM generate_series(1, 20000) n`,
	`INSERT INTO version SELECT 'filler-' || n, 1, 0, 0, '{}', '-', '', 'human', '', now(), '-'
FROM generate_series(1, 20000) n`,
	`INSERT INTO admission SELECT 'filler-' || n, 'filler-' || n, 1, 0, 0, 'works', '{}', current_date + 90,
  'admitted', '-', '-', now(), '-', now(), '', '', '', now() FROM generate_series(1, 20000) n`,
	"ANALYZE entry, version, admission",
}

// counted reads what PostgreSQL has done with every table.
const counted = `SELECT relname, seq_scan, coalesce(idx_scan, 0), coalesce(idx_tup_fetch, 0),
  heap_blks_read + heap_blks_hit + coalesce(idx_blks_read + idx_blks_hit, 0)
FROM pg_stat_user_tables JOIN pg_statio_user_tables USING (relid, relname)`

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// work is what PostgreSQL has done with a table.
type work struct {
	// scans counts how often it was read from its beginning, lookups how often through an index.
	scans, lookups, rows, pages int64
}

// full returns the store of a full registry. It has one connection, so that everything happens in turn.
func full(t *testing.T) *store.Store {
	t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	installation := servicetest.New(t)
	settings := storetest.Settings(t, installation)
	settings["DATABASE_CONNECTIONS"] = "1"
	opened, err := storetest.OpenWith(t, installation, settings, steps)
	if err != nil {
		t.Fatal(err)
	}
	err = opened.Write(t.Context(), func(tx pgx.Tx) error {
		for _, statement := range fill {
			if _, err := tx.Exec(t.Context(), statement); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return opened
}

// done returns what PostgreSQL has done until now, by the names of the tables. A connection hands in its
// numbers at the end of a transaction, but at once only if somebody has asked for that.
func done(t *testing.T, database *store.Store) map[string]work {
	t.Helper()
	err := database.Read(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "SELECT pg_stat_force_next_flush()")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]work{}
	err = database.Read(t.Context(), func(tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), counted)
		if err != nil {
			return err
		}
		var table string
		var of work
		_, err = pgx.ForEachRow(rows, []any{&table, &of.scans, &of.lookups, &of.rows, &of.pages}, func() error {
			found[table] = of
			return nil
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestACheckReadsAFewRowsOfAFullRegistry(t *testing.T) {
	database := full(t)
	records := postgres.New(database, nil, nil)
	for name, number := range map[string]*registry.Number{"whatever is in force": nil, "a version": {Major: 1}} {
		before := done(t, database)
		for range checks {
			found, err := records.Matches(t.Context(), registry.Question{
				Kind: registry.Model, Subject: "filler-777", Area: "works", Number: number,
			})
			if err != nil || len(found) != 1 || found[0].State != registry.Admitted {
				t.Fatalf("%s: %+v, %v", name, found, err)
			}
		}
		var read int64
		for table, now := range done(t, database) {
			var least, most int64
			if slices.Contains(asked, table) {
				least, most = checks, checks*lookups
			}
			was := before[table]
			did := work{
				scans: now.scans - was.scans, lookups: now.lookups - was.lookups, rows: now.rows - was.rows,
				pages: now.pages - was.pages,
			}
			if did.scans != 0 || did.lookups < least || did.lookups > most || did.rows > most {
				t.Errorf("%s: %d checks do %+v with the table %s", name, checks, did, table)
			}
			read += did.pages
		}
		if read < checks || read > checks*pages {
			t.Errorf("%s: %d checks look at %d pages, more than %d or none", name, checks, read, checks*pages)
		}
	}
}
