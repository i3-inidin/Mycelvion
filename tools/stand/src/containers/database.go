// The server of the databases. It allows as many connections as all units together may open, so that none
// of them is refused under load although nothing is broken.

package containers

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

const (
	databaseImage = "postgres:18.7-trixie@sha256:6ffe8a1f493d046f17c6ba72238347d9b9c63bf90d1dd385ecee394942eaf8bc"

	// unitConnections and programConnections are how many connections an instance of a unit and a program that
	// is not ours may open. The stand says so to each of them, with the numbers that are the defaults of
	// go-store. A unit in Rust needs fewer and does not read the setting.
	unitConnections    = 10
	programConnections = 50
	// spare is what the server allows beyond the units. PostgreSQL keeps three connections for its
	// administrator, and one that has just ended counts for a moment longer.
	spare = 10

	// databaseMemory is what the server needs without any connection, and connectionMemory what each may need
	// in addition, in MiB. With 97 connections it was measured at 454 MiB in all.
	databaseMemory   = 256
	connectionMemory = 4
	// databaseProcesses is how many processes the server has besides the one of each connection.
	databaseProcesses = 100

	// allowance asks the server how many connections everybody together can have who is not its administrator.
	allowance = `SELECT current_setting('max_connections')::int
		- current_setting('superuser_reserved_connections')::int - current_setting('reserved_connections')::int`
)

// connectionsOf returns how many connections to its database an instance of a unit may open.
func connectionsOf(unit installation.Unit) int {
	if unit.Program != nil {
		return programConnections
	}
	return unitConnections
}

// demand returns how many connections all containers together may open, from the settings that they get.
func demand(services map[string]service) (int, error) {
	total := 0
	for name, each := range services {
		for setting := range each.Environment {
			prefix, uses := strings.CutSuffix(setting, "_DATABASE_ADDRESS")
			if !uses {
				continue
			}
			number, err := strconv.Atoi(each.Environment[prefix+"_DATABASE_CONNECTIONS"])
			if err != nil {
				return 0, fmt.Errorf("nobody says how many connections to its database %s may open: %w", name, err)
			}
			total += number
		}
	}
	return total, nil
}

// database returns PostgreSQL with post-quantum TLS only, for this number of connections of units. A client
// needs a certificate of the installation and a password.
func (s *Stand) database(connections int) service {
	described := s.container(databaseName, databaseImage)
	described.Environment = map[string]string{ //nolint:gosec // names the file of the password
		"PGDATA": "/data/database", "POSTGRES_PASSWORD_FILE": "/run/input/password",
	}
	described.Volumes = []volume{
		s.input("programs/"+databaseName, "/run/input"), s.mount("data/"+databaseName, "/data"),
	}
	described.Temporary = []string{"/tmp", "/var/run/postgresql"}
	allowed := connections + spare
	described.Memory = fmt.Sprintf("%dm", databaseMemory+allowed*connectionMemory)
	described.Processes = databaseProcesses + allowed
	described.Command = []string{"postgres"}
	for _, setting := range []string{
		"ssl=on", "ssl_min_protocol_version=TLSv1.3", "ssl_groups=X25519MLKEM768",
		"ssl_cert_file=/run/input/identity.pem", "ssl_key_file=/run/input/identity.pem",
		"ssl_ca_file=/run/input/anchors.pem", "hba_file=/run/input/access.conf",
		fmt.Sprintf("max_connections=%d", allowed),
	} {
		described.Command = append(described.Command, "-c", setting)
	}
	return described
}

// checkConnections compares what all units together may open with what the running server allows.
func (s *Stand) checkConnections(ctx context.Context, connection *pgx.Conn) error {
	content, err := s.written()
	if err != nil {
		return err
	}
	needed, err := demand(content.Services)
	if err != nil {
		return err
	}
	var allowed int
	if err := connection.QueryRow(ctx, allowance).Scan(&allowed); err != nil {
		return fmt.Errorf("ask the database how many connections it allows: %w", err)
	}
	fmt.Printf("all units together may open %d connections to the database, which allows %d\n", needed, allowed)
	return enough(needed, allowed)
}

// enough fails when units would be refused under load although nothing is broken.
func enough(needed, allowed int) error {
	if needed <= allowed {
		return nil
	}
	return fmt.Errorf("all units together may open %d connections, but %s allows them only %d: raise its "+
		"max_connections, or lower MYCELVION_<KNN>_DATABASE_CONNECTIONS of units", needed, databaseName, allowed)
}

// written reads the file from which the containers were made.
func (s *Stand) written() (content file, err error) {
	text, err := os.ReadFile(s.path("compose.json"))
	if err == nil {
		err = json.Unmarshal(text, &content)
	}
	return content, err
}
