// The connection of the administrator.

package databases

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// own names every setting that pgx would otherwise take from variables such as PGREQUIREAUTH or
// PGTARGETSESSIONATTRS, from the service file that PGSERVICE means, or from files in the home directory. What
// is named here wins over all of them. Host, login and TLS are replaced afterwards.
//
// The password goes only to a server that asks for it with SCRAM-SHA-256: it would let anybody in with the
// method trust, so that every password looked right, and read the password with the method password. The
// binding of the password to the channel is not defined for ML-DSA (RFC 5929).
const own = "host=localhost port=5432 user=none password='' passfile='' database=postgres connect_timeout=10 " +
	"sslmode=disable sslnegotiation=postgres sslrootcert='' target_session_attrs=any " +
	"min_protocol_version=3.0 max_protocol_version=3.0 require_auth=scram-sha-256 channel_binding=disable " +
	"default_query_exec_mode=cache_statement statement_cache_capacity=512 description_cache_capacity=512"

// ErrMethod means that the server does not ask for a password with SCRAM-SHA-256. It has got none then.
var ErrMethod = errors.New("the database server does not ask for the password with SCRAM-SHA-256, so it did not " +
	"get it. Whoever runs the server has to set the method scram-sha-256 for this login in pg_hba.conf, instead " +
	"of trust, password or another one, and let the server read its rules again")

// Administrator is a login that customers create together with the server. It may make logins and databases.
type Administrator struct {
	// Address has host and port of the server.
	Address string
	// User and Password sign in at the database postgres.
	User, Password string
}

// Connect signs in at the server. Nothing comes from the variables and files that PostgreSQL clients read by
// themselves; if PGSERVICE names a service that does not exist, that is an error.
func Connect(ctx context.Context, administrator Administrator, channel *tls.Config) (*pgx.Conn, error) {
	settings, err := pgx.ParseConfig(own)
	if err != nil {
		return nil, fmt.Errorf("prepare the connection to the database server: %w", err)
	}
	host, port, err := net.SplitHostPort(administrator.Address)
	if err != nil {
		return nil, fmt.Errorf("address of the database server: %w", err)
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return nil, fmt.Errorf("port of the database server: %w", err)
	}
	settings.Host, settings.Port, settings.TLSConfig, settings.Fallbacks = host, uint16(number), channel, nil
	settings.User, settings.Password = administrator.User, administrator.Password
	settings.RuntimeParams = map[string]string{"application_name": "k18-setup", "timezone": "UTC"}
	connection, err := signIn(ctx, settings)
	if err != nil {
		return nil, fmt.Errorf("the database server: %w", err)
	}
	return connection, nil
}

// signIn opens a connection, and says for people when the server asks in the wrong way.
func signIn(ctx context.Context, settings *pgx.ConnConfig) (*pgx.Conn, error) {
	connection, err := pgx.ConnectConfig(ctx, settings)
	// The error has no type of its own. A test with a real server fails when pgx says it in another way.
	if err != nil && strings.Contains(err.Error(), "authentication method requirement") {
		return nil, fmt.Errorf("%w: %w", ErrMethod, err)
	}
	return connection, err
}
