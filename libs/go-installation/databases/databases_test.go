// Tests of the preparation with a real PostgreSQL server.

package databases_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/i3-inidin/Mycelvion/libs/go-installation/databases"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// connect signs in at the server of the tests, as its administrator or as somebody else.
func connect(t *testing.T, change func(*databases.Administrator)) (*pgx.Conn, error) {
	t.Helper()
	own := servicetest.New(t)
	address, password := storetest.Administrator(t, own)
	administrator := databases.Administrator{Address: address, User: "postgres", Password: password}
	if change != nil {
		change(&administrator)
	}
	channel := own.Identity("k18-setup").ClientTLS("k18-database")
	connection, err := databases.Connect(t.Context(), administrator, channel)
	if err == nil {
		t.Cleanup(func() { _ = connection.Close(context.WithoutCancel(t.Context())) })
	}
	return connection, err
}

// server returns the connection of the administrator.
func server(t *testing.T) *pgx.Conn {
	t.Helper()
	connection, err := connect(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	return connection
}

// prepare prepares the database of one unit and returns what was said about it, one line for each item.
func prepare(t *testing.T, connection *pgx.Conn, workload, directory string) string {
	t.Helper()
	items, err := databases.Prepare(t.Context(), connection, []string{workload}, directory)
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, len(items))
	for index, item := range items {
		lines[index] = item.String()
	}
	return strings.Join(lines, "\n")
}

func TestPrepareMakesALoginAndItsDatabase(t *testing.T) {
	connection, directory := server(t), filepath.Join(t.TempDir(), "new", "passwords")
	const made = "login k05_first: made\ndatabase k05_first: made"
	if said := prepare(t, connection, "k05-first", directory); said != made {
		t.Errorf("the first time:\n%s", said)
	}
	path := filepath.Join(directory, "k05-first", "password")
	for each, rights := range map[string]os.FileMode{
		path: 0o600, filepath.Dir(path): 0o700, directory: 0o700, filepath.Dir(directory): 0o700,
	} {
		information, err := os.Stat(each)
		if err != nil {
			t.Fatal(err)
		}
		if information.Mode().Perm() != rights {
			t.Errorf("%s has the rights %s", each, information.Mode())
		}
	}
	before, err := os.ReadFile(path) //nolint:gosec // the file of this test
	if err != nil {
		t.Fatal(err)
	}

	// The second time it signs in with the password, so the login works.
	if said := prepare(t, connection, "k05-first", directory); said != strings.ReplaceAll(made, "made", "right") {
		t.Errorf("the second time:\n%s", said)
	}
	after, err := os.ReadFile(path) //nolint:gosec // the file of this test
	if err != nil || string(after) != string(before) {
		t.Errorf("the password has changed, %v", err)
	}
	var kept string
	if err := connection.QueryRow(t.Context(), "SELECT rolpassword FROM pg_authid WHERE rolname = 'k05_first'").
		Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(kept, "SCRAM-SHA-256$4096:") || strings.Contains(kept, string(before)) {
		t.Error("the server has something else than a verifier")
	}
}

func TestPrepareLeavesAloneWhatIsDifferent(t *testing.T) {
	connection, directory := server(t), t.TempDir()
	prepare(t, connection, "k05-third", directory)
	for _, each := range []struct{ statement, sentence string }{
		{
			"ALTER ROLE k05_third CREATEDB",
			"login k05_third: different (it may make databases)",
		},
		{
			"ALTER ROLE k05_third NOCREATEDB SUPERUSER",
			"login k05_third: different (it is a superuser)",
		},
		{
			"ALTER ROLE k05_third NOCREATEDB NOLOGIN",
			"login k05_third: different (it may not sign in)",
		},
		{
			"GRANT pg_read_all_data TO k05_third",
			`login k05_third: different (it is a member of "pg_read_all_data" and can use its rights)`,
		},
		{
			"GRANT pg_execute_server_program TO k05_third WITH INHERIT FALSE, SET FALSE",
			`different (it is a member of "pg_execute_server_program" and can use its rights)`,
		},
		{
			"CREATE ROLE k05_member IN ROLE k05_third",
			`login k05_third: different ("k05_member" is a member of it and can use its rights)`,
		},
		{
			"GRANT CONNECT ON DATABASE k05_third TO PUBLIC",
			"database k05_third: different (every login of the server may connect to it; this statement ends " +
				`that: REVOKE CONNECT ON DATABASE "k05_third" FROM PUBLIC)`,
		},
		{
			"ALTER ROLE k05_third PASSWORD 'another one'",
			"different (the password in its file is not that of the login)",
		},
		{
			"ALTER DATABASE k05_third OWNER TO postgres",
			`database k05_third: different (its owner is "postgres", not "k05_third")`,
		},
		{
			"REVOKE CONNECT ON DATABASE k05_third FROM k05_third",
			"different (the server refuses it: ",
		},
	} {
		undo := change(t, connection, each.statement)
		if said := prepare(t, connection, "k05-third", directory); !strings.Contains(said, each.sentence) {
			t.Errorf("after %s:\n%s", each.statement, said)
		}
		undo()
	}
	if said := prepare(t, connection, "k05-third", directory); strings.Count(said, ": right") != 2 {
		t.Errorf("after all changes:\n%s", said)
	}
}

func TestALoginOpensOnlyItsOwnDatabase(t *testing.T) {
	connection, directory := server(t), t.TempDir()
	prepare(t, connection, "k05-tenth", directory)
	prepare(t, connection, "k05-eleventh", directory)
	var own, other bool
	if err := connection.QueryRow(t.Context(), `SELECT has_database_privilege('k05_tenth', 'k05_tenth', 'CONNECT'),
		has_database_privilege('k05_tenth', 'k05_eleventh', 'CONNECT')`).Scan(&own, &other); err != nil {
		t.Fatal(err)
	}
	if !own || other {
		t.Errorf("it may connect to its own database: %t, to another one: %t", own, other)
	}
}

// The server compares what somebody proves with the verifier that this package has made.
func TestOnlyTheRightPasswordOpensALogin(t *testing.T) {
	connection, directory := server(t), t.TempDir()
	prepare(t, connection, "k05-ninth", directory)
	text, err := os.ReadFile(filepath.Join(directory, "k05-ninth", "password")) //nolint:gosec // of this test
	if err != nil {
		t.Fatal(err)
	}
	const user = "k05_ninth"
	unit, err := connect(t, func(login *databases.Administrator) { login.User, login.Password = user, string(text) })
	if err != nil {
		t.Fatalf("the server refuses the password that was made: %v", err)
	}
	var who string
	if err := unit.QueryRow(t.Context(), "SELECT current_user::text").Scan(&who); err != nil || who != user {
		t.Errorf("the server knows it as %q, %v", who, err)
	}
	var refused *pgconn.PgError
	other := strings.Repeat("0", len(text))
	_, err = connect(t, func(login *databases.Administrator) { login.User, login.Password = user, other })
	if !errors.As(err, &refused) || refused.Code != "28P01" {
		t.Errorf("with another password: %v", err)
	}
}

func TestPrepareNeedsTheRight(t *testing.T) {
	connection, directory := server(t), t.TempDir()
	prepare(t, connection, "k05-seventh", directory)
	text, err := os.ReadFile(filepath.Join(directory, "k05-seventh", "password")) //nolint:gosec // of this test
	if err != nil {
		t.Fatal(err)
	}
	const user = "k05_seventh"
	poor, err := connect(t, func(administrator *databases.Administrator) {
		administrator.User, administrator.Password = user, string(text)
	})
	if err != nil {
		t.Fatal(err)
	}
	items, err := databases.Prepare(t.Context(), poor, []string{"k05-eighth"}, t.TempDir())
	if len(items) != 0 || err == nil || !strings.Contains(err.Error(), "the administrator has no right to do this") {
		t.Errorf("it has made %v, %v", items, err)
	}
	_, err = connect(t, func(administrator *databases.Administrator) { administrator.Password = "a guess" })
	if err == nil || strings.Contains(err.Error(), "a guess") {
		t.Errorf("with a wrong password: %v", err)
	}
}

// change changes the login or the database k05_third and returns what puts everything back.
func change(t *testing.T, connection *pgx.Conn, statement string) (undo func()) {
	t.Helper()
	var kept string
	if err := connection.QueryRow(t.Context(), "SELECT rolpassword FROM pg_authid WHERE rolname = 'k05_third'").
		Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(t.Context(), statement); err != nil {
		t.Fatal(err)
	}
	return func() {
		for _, each := range []string{
			fmt.Sprintf("ALTER ROLE k05_third LOGIN NOSUPERUSER NOCREATEDB PASSWORD '%s'", kept),
			"ALTER DATABASE k05_third OWNER TO k05_third",
			"GRANT CONNECT ON DATABASE k05_third TO k05_third",
			"REVOKE CONNECT ON DATABASE k05_third FROM PUBLIC",
			"REVOKE pg_read_all_data, pg_execute_server_program FROM k05_third",
			"DROP ROLE IF EXISTS k05_member",
		} {
			if _, err := connection.Exec(t.Context(), each); err != nil {
				t.Fatal(err)
			}
		}
	}
}
