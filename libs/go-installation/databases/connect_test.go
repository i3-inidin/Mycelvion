// Tests of how this package signs in, with a server that has other rules than it should.

package databases_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-installation/databases"
)

// settle is how long a server may take until its new rules count.
const settle = 10 * time.Second

// load gives the server these rules for sign-ins and waits until they count.
func load(t *testing.T, connection *pgx.Conn, rules string, count func() bool) {
	t.Helper()
	var file string
	if err := connection.QueryRow(t.Context(), "SHOW hba_file").Scan(&file); err != nil {
		t.Fatal(err)
	}
	lines := strings.Join(strings.Split(strings.TrimSpace(rules), "\n"), "'), ('")
	for _, statement := range []string{
		"COPY (VALUES ('" + lines + "')) TO '" + file + "'", "SELECT pg_reload_conf()",
	} {
		if _, err := connection.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	for end := time.Now().Add(settle); !count(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("these rules do not count as they should:\n%s", rules)
		}
	}
}

// With the method trust every password looks right, and with the method password the server reads it.
func TestOnlyAServerThatAsksWithSCRAMGetsAPassword(t *testing.T) {
	connection, directory := server(t), t.TempDir()
	const right = "login k05_twelfth: right\ndatabase k05_twelfth: right"
	prepare(t, connection, "k05-twelfth", directory)
	var usual string
	if err := connection.QueryRow(t.Context(), "SELECT pg_read_file(current_setting('hba_file'))").
		Scan(&usual); err != nil {
		t.Fatal(err)
	}
	defer load(t, connection, usual, func() bool {
		_, err := connect(t, nil)
		return err == nil && prepare(t, connection, "k05-twelfth", directory) == right
	})
	for _, method := range []string{"trust", "password"} {
		rule := " all " + method + " clientcert=verify-ca\n"
		load(t, connection, "hostssl all postgres"+rule+usual, func() bool {
			_, err := connect(t, nil)
			return errors.Is(err, databases.ErrMethod)
		})
		load(t, connection, "hostssl all k05_twelfth"+rule+usual, func() bool {
			said := prepare(t, connection, "k05-twelfth", directory)
			return strings.HasPrefix(said, "login k05_twelfth: different ("+databases.ErrMethod.Error()+")\n")
		})
	}
}

func TestVariablesOfTheMachineChangeNothing(t *testing.T) {
	server(t) // it has to run before the variables are there, because the library of the tests reads them
	services := filepath.Join(t.TempDir(), "services")
	const service = "[other]\ntarget_session_attrs=standby\nrequire_auth=md5\nstatement_cache_capacity=none\n"
	if err := os.WriteFile(services, []byte(service), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"PGHOST": "first.test,second.test", "PGPORT": "1,2,3", "PGUSER": "somebody", "PGOPTIONS": "-c nothing=1",
		"PGTARGETSESSIONATTRS": "standby", "PGREQUIREAUTH": "md5", "PGCHANNELBINDING": "require",
		"PGMINPROTOCOLVERSION": "4", "PGMAXPROTOCOLVERSION": "1", "PGCONNECT_TIMEOUT": "never",
		"PGSSLMODE": "verify-full", "PGSSLNEGOTIATION": "direct", "PGSSLROOTCERT": services + ".none",
		"PGSERVICEFILE": services, "PGSERVICE": "other",
	} {
		t.Setenv(name, value)
	}
	if _, err := connect(t, nil); err != nil {
		t.Error(err)
	}
	t.Setenv("PGSERVICE", "missing")
	if _, err := connect(t, nil); err == nil {
		t.Error("nobody says that the service is missing")
	}
}
