// Package storetest gives tests a real PostgreSQL server in a container. It is reached as in
// production: TLS 1.3 with X25519MLKEM768 only, certificates of the test's installation on both
// sides, and a password. Docker must be on the machine; without it the tests fail.
package storetest

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
)

const (
	image = "postgres:18.7-trixie@sha256:6ffe8a1f493d046f17c6ba72238347d9b9c63bf90d1dd385ecee394942eaf8bc"
	// workload is the name in the server's certificate.
	workload  = "k18-database"
	startWait = 2 * time.Minute

	access = "local all all trust\nhostssl all all all scram-sha-256 clientcert=verify-ca\n"
	// start gives the server its files with the owner it asks for, and then runs the image as usual.
	start = `install -d -o postgres -m 700 /run/tls && install -o postgres -m 600 /input/* /run/tls/ &&
exec docker-entrypoint.sh postgres -c ssl=on -c ssl_min_protocol_version=TLSv1.3 -c ssl_groups=X25519MLKEM768 \
  -c ssl_cert_file=/run/tls/server.crt -c ssl_key_file=/run/tls/server.key -c ssl_ca_file=/run/tls/anchor.crt \
  -c hba_file=/run/tls/access.conf -c fsync=off`
)

// database is the one server of a test process.
type database struct {
	container string
	address   string
	password  string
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
		remove := exec.Command("docker", "rm", "--force", running.container) //nolint:gosec // own container
		if err := remove.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "the database container is left:", err)
			return 1
		}
	}
	return code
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
		"DATABASE_ADDRESS": server.address, "DATABASE_NAME": name, "DATABASE_USER": name,
		"DATABASE_PASSWORD_FILE": file, "DATABASE_SERVER": workload,
	}
}

// Open returns a store with the given migrations, for tests of an adapter without its unit.
func Open(t *testing.T, installation *servicetest.Installation, migrations fs.FS) *store.Store {
	t.Helper()
	opened, err := OpenWith(t, installation, Settings(t, installation), migrations)
	if err != nil {
		t.Fatal(err)
	}
	return opened
}

// OpenWith opens a database with settings of Settings inside a small unit that lives as long as the
// test. It returns the error with which the unit's start ends.
func OpenWith(
	t *testing.T, installation *servicetest.Installation, settings map[string]string, migrations fs.FS,
) (*store.Store, error) {
	t.Helper()
	all := map[string]string{
		"INSTALLATION": "test", "PROFILE": "development", "LISTEN": "127.0.0.1:0", "HEALTH_LISTEN": "127.0.0.1:0",
		"START_WAIT": "5s",
	}
	for name, value := range settings {
		all[name] = value
	}
	reader := config.New("k09", func(name string) (string, bool) {
		value, found := all[strings.TrimPrefix(name, "MYCELVION_K09_")]
		return value, found
	})
	opened, ended := make(chan *store.Store, 1), make(chan error, 1)
	component := unit.Component{
		Workload: "k09", Version: "test", Catalogue: servicetest.Catalogue(t, "k09"),
		Enrol: func(context.Context, identity.Name, *config.Reader) (*identity.Identity, error) {
			return installation.Authority.Identity(context.WithoutCancel(t.Context()), "k09")
		},
		Build: func(ctx context.Context, base *unit.Base) (unit.Handler, error) {
			made, err := store.Open(ctx, base, migrations, "")
			if err != nil {
				return nil, err
			}
			opened <- made
			return base.Serve(server.Settings{})
		},
	}
	ctx, stop := context.WithCancel(context.Background())
	go func() { ended <- unit.Run(ctx, component, reader, slog.New(slog.DiscardHandler)) }()
	select {
	case made := <-opened:
		t.Cleanup(func() {
			stop()
			<-ended
		})
		return made, nil
	case err := <-ended:
		stop()
		return nil, err
	}
}

// launch starts the server with the first test that needs it.
func launch(t *testing.T, installation *servicetest.Installation) *database {
	t.Helper()
	starting.Lock()
	defer starting.Unlock()
	if running != nil {
		return running
	}
	files := installation.Files(workload)
	directory, err := os.MkdirTemp("", "storetest-*")
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{
		"server.crt": files.Certificate, "server.key": files.Key, "anchor.crt": files.Anchor,
		"access.conf": []byte(access),
	} {
		if err := os.WriteFile(filepath.Join(directory, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	started := &database{password: rand.Text()}
	started.container = docker(t, "run", "--detach", "--rm", "--publish", "127.0.0.1::5432",
		"--volume", directory+":/input:ro", "--env", "POSTGRES_PASSWORD="+started.password,
		"--entrypoint", "sh", image, "-c", start)
	running = started
	started.address = docker(t, "port", started.container, "5432/tcp")
	connect(t, installation, started)
	return started
}

// connect opens a connection of the administrator as soon as the server takes one.
func connect(t *testing.T, installation *servicetest.Installation, server *database) *pgx.Conn {
	t.Helper()
	settings, err := pgx.ParseConfig("postgres://postgres:" + server.password + "@" + server.address + "/postgres")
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
	logs := exec.Command("docker", "logs", "--tail", "40", server.container) //nolint:gosec // own container
	text, _ := logs.CombinedOutput()
	t.Fatalf("the database does not answer: %v\n%s", last, text)
	return nil
}

// docker runs a command and returns the first line of its output.
func docker(t *testing.T, arguments ...string) string {
	t.Helper()
	output, err := exec.Command("docker", arguments...).Output() //nolint:gosec // arguments are fixed above
	if err != nil {
		var failed *exec.ExitError
		if errors.As(err, &failed) {
			t.Fatalf("docker %s: %v\n%s", arguments[0], err, failed.Stderr)
		}
		t.Fatalf("docker %s: %v", arguments[0], err)
	}
	line, _, _ := strings.Cut(string(output), "\n")
	return strings.TrimSpace(line)
}
