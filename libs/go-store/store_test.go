// Tests of connection, schema and transactions with a real PostgreSQL server.

package store_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// schema returns migrations from SQL texts, numbered in their order.
func schema(steps ...string) fs.FS {
	files := fstest.MapFS{}
	for index, step := range steps {
		files["000"+string(rune('1'+index))+"_step.sql"] = &fstest.MapFile{Data: []byte(step)}
	}
	return files
}

// note is a table for tests.
const note = "CREATE TABLE note (id integer CONSTRAINT note_once PRIMARY KEY, text text NOT NULL)"

// add returns work that adds a note.
func add(ctx context.Context, id int) func(pgx.Tx) error {
	return func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO note VALUES ($1, 'x')", id)
		return err
	}
}

// count returns the number of notes.
func count(t *testing.T, from *store.Store) int {
	t.Helper()
	var found int
	err := from.Read(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT count(*) FROM note").Scan(&found)
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestConnectionIsPostQuantumAndTheClientIsKnown(t *testing.T) {
	opened := storetest.Open(t, servicetest.New(t), nil)
	err := opened.Read(t.Context(), func(tx pgx.Tx) error {
		channel, encrypted := tx.Conn().PgConn().Conn().(*tls.Conn)
		if !encrypted {
			return errors.New("the connection is not encrypted")
		}
		state := channel.ConnectionState()
		if state.Version != tls.VersionTLS13 || state.CurveID != tls.X25519MLKEM768 ||
			state.PeerCertificates[0].SignatureAlgorithm != x509.MLDSA65 {
			t.Errorf("version %x, group %s, certificate %s",
				state.Version, state.CurveID, state.PeerCertificates[0].SignatureAlgorithm)
		}
		var issuer string
		err := tx.QueryRow(t.Context(),
			"SELECT issuer_dn FROM pg_stat_ssl WHERE pid = pg_backend_pid()").Scan(&issuer)
		if !strings.Contains(issuer, "Mycelvion") {
			t.Errorf("the server sees a client certificate by %q", issuer)
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
}

func TestATransactionIsKeptOnlyWithoutAnError(t *testing.T) {
	opened, ctx := storetest.Open(t, servicetest.New(t), schema(note)), t.Context()
	if err := opened.Write(ctx, add(ctx, 1)); err != nil {
		t.Fatal(err)
	}
	refusal := errors.New("the unit refuses")
	err := opened.Write(ctx, func(tx pgx.Tx) error { return errors.Join(add(ctx, 2)(tx), refusal) })
	if !errors.Is(err, refusal) || count(t, opened) != 1 {
		t.Errorf("%d notes after %v", count(t, opened), err)
	}
	if err := opened.Read(ctx, add(ctx, 3)); err == nil {
		t.Error("reading can write")
	}
}

func TestErrorsOfTheDatabaseGetAReason(t *testing.T) {
	opened, ctx := storetest.Open(t, servicetest.New(t), schema(note)), t.Context()
	if err := opened.Write(ctx, add(ctx, 1)); err != nil {
		t.Fatal(err)
	}
	repeated := opened.Write(ctx, add(ctx, 1))
	if !store.Repeats(repeated, "note_once") || !store.Repeats(repeated, "") || store.Repeats(repeated, "other") {
		t.Errorf("a second row with the same key gives %v", repeated)
	}
	if found, isProblem := problem.As(repeated); !isProblem || found.Code != "k09.internal.unexpected" {
		t.Errorf("a defect gives %v", repeated)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	late := opened.Write(short, func(tx pgx.Tx) error {
		_, err := tx.Exec(short, "SELECT pg_sleep(5)")
		return err
	})
	if found, isProblem := problem.As(late); !isProblem || found.Code != "k09.unavailable.provider" {
		t.Errorf("no answer in time gives %v", late)
	}
}

func TestAnOutageIsReportedAndEnds(t *testing.T) {
	opened, ctx := storetest.Open(t, servicetest.New(t), schema(note)), t.Context()
	storetest.Outage(t, func() {
		err := opened.Write(ctx, add(ctx, 1))
		if found, isProblem := problem.As(err); !isProblem || found.Code != "k09.unavailable.provider" {
			t.Errorf("a stopped database gives %v", err)
		}
	})
	for end := time.Now().Add(30 * time.Second); opened.Write(ctx, add(ctx, 1)) != nil; {
		if time.Now().After(end) {
			t.Fatal("the store does not find the database again")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if found := count(t, opened); found != 1 {
		t.Errorf("%d notes after the outage", found)
	}
}

// A unit that needs its database is not ready without it; one that goes on says so in a notice.
func TestAnOutageIsAReasonOrANotice(t *testing.T) {
	installation, units := servicetest.New(t), map[string]*unit.Health{}
	database := unit.Missing{Component: "k18-database", Code: "k09.unavailable.provider"}
	for name, options := range map[string][]store.Option{"needed": nil, "dispensable": {store.Dispensable}} {
		_, err := unittest.Run(t, installation, "k09", storetest.Settings(t, installation),
			func(ctx context.Context, base *unit.Base) error {
				units[name] = base.Health
				_, err := store.Open(ctx, base, nil, "", options...)
				return err
			})
		if err != nil {
			t.Fatal(err)
		}
	}
	named := func(texts []string) bool {
		return slices.ContainsFunc(texts, func(text string) bool { return strings.HasPrefix(text, "database: ") })
	}
	storetest.Outage(t, func() {
		for name, health := range units {
			report := health.Report()
			if named(report.Reasons) != (name == "needed") || named(report.Notices) != (name == "dispensable") {
				t.Errorf("%s: reasons %v, notices %v", name, report.Reasons, report.Notices)
			}
			if name == "needed" && !slices.Contains(report.WaitsFor, database) {
				t.Errorf("the unit waits for %v", report.WaitsFor)
			}
		}
	})
}

func TestTheLastWorkStillReachesTheDatabase(t *testing.T) {
	installation := servicetest.New(t)
	settings := storetest.Settings(t, installation)
	stop, err := unittest.Run(t, installation, "k09", settings, func(ctx context.Context, base *unit.Base) error {
		opened, err := store.Open(ctx, base, schema(note), "")
		if err != nil {
			return err
		}
		opened.Last(func(context.Context) error { return errors.New("this does not keep the next from its turn") })
		opened.Last(func(ctx context.Context) error { return opened.Write(ctx, add(ctx, 1)) })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	stop()
	again, err := storetest.OpenWith(t, installation, settings, schema(note))
	if err != nil {
		t.Fatal(err)
	}
	if found := count(t, again); found != 1 {
		t.Errorf("%d notes after the end of the unit", found)
	}
}

func TestSchemaMovesForwardOnce(t *testing.T) {
	installation := servicetest.New(t)
	settings := storetest.Settings(t, installation)
	for _, steps := range []fs.FS{schema(note), schema(note), schema(note, "ALTER TABLE note ADD more text")} {
		if _, err := storetest.OpenWith(t, installation, settings, steps); err != nil {
			t.Fatal(err)
		}
	}
	for name, steps := range map[string]fs.FS{
		"changed after it ran": schema(note+" ", "ALTER TABLE note ADD more text"),
		"older than the data":  schema(note),
		"a broken step":        schema(note, "ALTER TABLE note ADD more text", "CREATE TABL x"),
		"a gap":                fstest.MapFS{"0002_step.sql": {Data: []byte("SELECT 1")}},
		"another name":         fstest.MapFS{"first.sql": {Data: []byte("SELECT 1")}},
	} {
		if _, err := storetest.OpenWith(t, installation, settings, steps); !errors.Is(err, store.ErrSchema) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestALibraryHasTablesOfItsOwn(t *testing.T) {
	installation := servicetest.New(t)
	settings := storetest.Settings(t, installation)
	library, unit := store.Part{Name: "notes", Files: schema(note)}, schema("ALTER TABLE note ADD more text")
	for range 2 {
		if _, err := storetest.OpenWith(t, installation, settings, unit, library); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"", "store", "unit"} {
		library.Name = name
		if _, err := storetest.OpenWith(t, installation, settings, unit, library); !errors.Is(err, store.ErrSchema) {
			t.Errorf("a library with the name %q: %v", name, err)
		}
	}
}

func TestStartEndsWithoutTheRightToEnter(t *testing.T) {
	installation := servicetest.New(t)
	settings := storetest.Settings(t, installation)
	settings["DATABASE_NAME"] = "somewhere_else"
	if _, err := storetest.OpenWith(t, installation, settings, nil); err == nil {
		t.Error("a database that does not exist was opened")
	}
	settings = storetest.Settings(t, installation)
	settings["DATABASE_SERVER"] = "k18-other"
	if _, err := storetest.OpenWith(t, installation, settings, nil); err == nil {
		t.Error("a server with another name was trusted")
	}
	settings["DATABASE_ADDRESS"] = "no port"
	if _, err := storetest.OpenWith(t, installation, settings, nil); err == nil ||
		!strings.Contains(err.Error(), "MYCELVION_K09_DATABASE_ADDRESS") {
		t.Errorf("a malformed address gives %v", err)
	}
}
