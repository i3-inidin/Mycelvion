// Package storetest gives tests a real PostgreSQL server in a container. It is reached as in
// production: TLS 1.3 with X25519MLKEM768 only, certificates of the test's installation on both
// sides, and a password. Docker must be on the machine; without it the tests fail.
package storetest

import (
	"context"
	"crypto/rand"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
)

const (
	image = "postgres:18.7-trixie@sha256:6ffe8a1f493d046f17c6ba72238347d9b9c63bf90d1dd385ecee394942eaf8bc"
	// workload is the name in the server's certificate.
	workload  = "k18-database"
	port      = 5432
	startWait = 30 * time.Second

	access = "local all all trust\nhostssl all all all scram-sha-256 clientcert=verify-ca\n"
	// start gives the server its files with the owner it asks for, and then runs the image as usual.
	start = `install -d -o postgres -m 700 /run/tls && install -o postgres -m 600 /input/* /run/tls/ &&
exec docker-entrypoint.sh postgres -c ssl=on -c ssl_min_protocol_version=TLSv1.3 -c ssl_groups=X25519MLKEM768 \
  -c ssl_cert_file=/run/tls/server.crt -c ssl_key_file=/run/tls/server.key -c ssl_ca_file=/run/tls/anchor.crt \
  -c hba_file=/run/tls/access.conf -c fsync=off`
)

// database is the one server of a test process.
type database struct {
	*containertest.Container
	password string
}

var (
	starting sync.Mutex
	running  *database
	number   atomic.Int64
)

// Main runs the tests of a package and removes the server afterwards:
//
//	func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }
func Main(m *testing.M) int {
	code := m.Run()
	if running != nil {
		if err := running.Remove(); err != nil {
			fmt.Fprintln(os.Stderr, "the database is left:", err)
			return 1
		}
	}
	return code
}

// Outage runs a function while the server is stopped. Tests that use it do not run in parallel.
func Outage(t *testing.T, during func()) {
	t.Helper()
	if err := running.Stop(); err != nil {
		t.Fatal(err)
	}
	// The other tests need the server also when the function ends this one.
	defer func() {
		if err := running.Continue(); err != nil {
			t.Error(err)
		}
	}()
	during()
}

// Vanishing changes settings so that they lead to the server on a way of its own, and returns a function
// that ends this way without a word, as if the server had lost its power. For other tests it goes on.
func Vanishing(t *testing.T, settings map[string]string) (vanish func()) {
	t.Helper()
	way, err := running.Join(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := way.Remove(); err != nil {
			t.Error(err)
		}
	})
	settings["DATABASE_ADDRESS"] = way.Address
	return func() {
		t.Helper()
		if err := way.Break(); err != nil {
			t.Fatal(err)
		}
	}
}

// Settings creates an empty database and returns the settings with which a unit opens it.
func Settings(t *testing.T, installation *servicetest.Installation) map[string]string {
	t.Helper()
	server := launch(t, installation)
	name, password := fmt.Sprintf("test_%d", number.Add(1)), rand.Text()
	administrator := connect(t, installation, server)
	for _, statement := range []string{
		fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s'", name, password),
		fmt.Sprintf("CREATE DATABASE %s OWNER %s", name, name),
	} {
		if _, err := administrator.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(t.TempDir(), "database")
	if err := os.WriteFile(file, []byte(password+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"DATABASE_ADDRESS": server.Address, "DATABASE_NAME": name, "DATABASE_USER": name,
		"DATABASE_PASSWORD_FILE": file, "DATABASE_SERVER": workload,
	}
}

// Administrator returns the address of the server and the password of its administrator postgres, for tests of
// whoever prepares databases. All tests of a process share the server.
func Administrator(t *testing.T, installation *servicetest.Installation) (address, password string) {
	t.Helper()
	server := launch(t, installation)
	return server.Address, server.password
}

// Open returns a store with the given migrations, for tests of an adapter without its unit.
func Open(
	t *testing.T, installation *servicetest.Installation, migrations fs.FS, options ...store.Option,
) *store.Store {
	t.Helper()
	opened, err := OpenWith(t, installation, Settings(t, installation), migrations, options...)
	if err != nil {
		t.Fatal(err)
	}
	return opened
}

// OpenWith opens a database with settings of Settings inside a small unit that lives as long as the
// test. It returns the error with which the unit's start ends.
func OpenWith(
	t *testing.T, installation *servicetest.Installation, settings map[string]string, migrations fs.FS,
	options ...store.Option,
) (*store.Store, error) {
	t.Helper()
	var opened *store.Store
	_, err := unittest.Run(t, installation, "k09", settings, func(ctx context.Context, base *unit.Base) error {
		made, err := store.Open(ctx, base, migrations, "", options...)
		opened = made
		return err
	})
	return opened, err
}

// launch starts the server with the first test that needs it.
func launch(t *testing.T, installation *servicetest.Installation) *database {
	t.Helper()
	starting.Lock()
	defer starting.Unlock()
	if running != nil {
		return running
	}
	files, password := installation.Files(workload), rand.Text()
	container, err := containertest.Run(containertest.Program{
		Image: image, Port: port,
		Files: map[string][]byte{
			"server.crt": files.Certificate, "server.key": files.Key, "anchor.crt": files.Anchor,
			"access.conf": []byte(access),
		},
		Options:   []string{"--env", "POSTGRES_PASSWORD=" + password, "--entrypoint", "sh"},
		Arguments: []string{"-c", start},
	})
	if err != nil {
		t.Fatal(err)
	}
	running = &database{Container: container, password: password}
	connect(t, installation, running)
	return running
}

// connect opens a connection of the administrator as soon as the server takes one.
func connect(t *testing.T, installation *servicetest.Installation, server *database) *pgx.Conn {
	t.Helper()
	settings, err := pgx.ParseConfig("postgres://postgres:" + server.password + "@" + server.Address + "/postgres")
	if err != nil {
		t.Fatal(err)
	}
	settings.TLSConfig, settings.Fallbacks = installation.Identity("k18").ClientTLS(workload), nil
	settings.ChannelBinding = "disable"
	var last error
	for end := time.Now().Add(startWait); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		connection, err := pgx.ConnectConfig(t.Context(), settings)
		if err == nil {
			t.Cleanup(func() { _ = connection.Close(context.WithoutCancel(t.Context())) })
			return connection
		}
		last = err
	}
	t.Fatalf("the database does not answer: %v\n%s", last, server.Log())
	return nil
}
