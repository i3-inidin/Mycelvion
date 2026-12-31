// Tests of the database of a program that is not ours: the program is a client without any secret, the
// server a real one.

package store_test

import (
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
)

// lending is a unit that gives its database to a program.
type lending struct {
	t       *testing.T
	address string
	health  *unit.Health
	stop    func()
}

// lend starts the unit; settings change those of its database.
func lend(t *testing.T, settings map[string]string) *lending {
	t.Helper()
	installation, made := servicetest.New(t), &lending{t: t}
	all := storetest.Settings(t, installation)
	for name, value := range settings {
		all[name] = value
	}
	var err error
	made.stop, err = unittest.Run(t, installation, "k09", all, func(ctx context.Context, base *unit.Base) error {
		listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		made.address, made.health = listener.Addr().String(), base.Health
		return store.Lend(base, listener)
	})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// connect opens a connection as the program does.
func (l *lending) connect(database, mode string) (*pgx.Conn, error) {
	l.t.Helper()
	address := "postgres://program@" + l.address + "/" + database + "?sslmode=" + mode
	connection, err := pgx.Connect(l.t.Context(), address)
	if err == nil {
		l.t.Cleanup(func() { _ = connection.Close(context.WithoutCancel(l.t.Context())) })
	}
	return connection, err
}

// refused checks that the program gets no connection to a database, for a reason of PostgreSQL.
func (l *lending) refused(database, code string) {
	l.t.Helper()
	_, err := l.connect(database, "disable")
	if refusal, isRefusal := errors.AsType[*pgconn.PgError](err); !isRefusal || refusal.Code != code {
		l.t.Errorf("the database %q gives %v, not %s", database, err, code)
	}
}

// eventually waits until something is so.
func eventually(t *testing.T, what string, isSo func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !isSo(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

func TestAProgramHasItsDatabaseWithoutASecret(t *testing.T) {
	made := lend(t, nil)
	var databases []string
	var last *pgx.Conn
	// The second one asks for TLS first, as programs do that nobody told not to.
	for name, mode := range map[string]string{"calendar": "disable", "mail_index": "prefer"} {
		connection, err := made.connect(name, mode)
		if err != nil {
			t.Fatal(err)
		}
		// Each has the table once, although both are in one database.
		if _, err := connection.Exec(t.Context(), note); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		var database, schema string
		var secured bool
		err = connection.QueryRow(t.Context(), `SELECT current_database(), current_schema(), ssl FROM pg_stat_ssl
			WHERE pid = pg_backend_pid()`).Scan(&database, &schema, &secured)
		if err != nil || schema != name || !secured {
			t.Errorf("%s works in the schema %q, secured: %v (%v)", name, schema, secured, err)
		}
		databases, last = append(databases, database), connection
	}
	if databases[0] != databases[1] {
		t.Errorf("the program has the databases %q", databases)
	}
	if again, err := made.connect("calendar", "disable"); err != nil {
		t.Error(err)
	} else if _, err := again.Exec(t.Context(), "INSERT INTO note VALUES (1, 'x')"); err != nil {
		t.Errorf("a new connection does not find the table: %v", err)
	}
	made.stop()
	if err := last.Ping(t.Context()); err == nil {
		t.Error("the program has a connection after the end of the unit")
	}
}

func TestAProgramIsRefusedInTheWordsOfPostgreSQL(t *testing.T) {
	made := lend(t, map[string]string{"DATABASE_CONNECTIONS": "1"})
	for _, name := range []string{"Calendar", "mail-index", "pg_catalog"} {
		made.refused(name, "3D000")
	}
	only, err := made.connect("calendar", "disable")
	if err != nil {
		t.Fatal(err)
	}
	made.refused("calendar", "53300")
	if err := only.Close(t.Context()); err != nil {
		t.Error(err)
	}
	eventually(t, "the place of a connection that has ended stays taken", func() bool {
		_, err := made.connect("calendar", "disable")
		return err == nil
	})
	if report := made.health.Report(); !report.Ready {
		t.Errorf("what the program did wrong makes the unit look ill: %v", report.Reasons)
	}
}

func TestAnOutageOfTheDatabaseReachesTheProgram(t *testing.T) {
	made := lend(t, nil)
	database := []unit.Missing{{Component: "k18-database", Code: "k09.unavailable.provider"}}
	storetest.Outage(t, func() {
		made.refused("calendar", "08006")
		report := made.health.Report()
		if !slices.Equal(report.WaitsFor, database) || !strings.HasPrefix(report.Reasons[0], "database: ") {
			t.Errorf("without a database the unit says %+v", report)
		}
	})
	eventually(t, "the program does not get its database again", func() bool {
		_, err := made.connect("calendar", "disable")
		return err == nil
	})
	if report := made.health.Report(); !report.Ready {
		t.Errorf("after the outage the unit says %v", report.Reasons)
	}
}

func TestOnlyTheProtocolOfPostgreSQLIsAnswered(t *testing.T) {
	made := lend(t, nil)
	for name, message := range map[string]string{
		"another protocol":       "GET / HTTP/1.1\r\nHost: companion\r\n\r\n",
		"the end of a statement": "\x00\x00\x00\x10\x04\xd2\x16\x2e\x00\x00\x00\x01\x00\x00\x00\x02",
		"only questions for TLS": strings.Repeat("\x00\x00\x00\x08\x04\xd2\x16\x2f", 3),
	} {
		connection, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", made.address)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(connection, message); err != nil {
			t.Error(err)
		}
		if answer, _ := io.ReadAll(connection); strings.Trim(string(answer), "N") != "" {
			t.Errorf("%s is answered with %q", name, answer)
		}
		_ = connection.Close()
	}
}
