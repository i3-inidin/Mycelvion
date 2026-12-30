// Package store connects a unit with its own PostgreSQL database: TLS 1.3 with the certificates of
// the installation, a schema that belongs to the program, and transactions that end with the request.
package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

const (
	connectTimeout = 5 * time.Second
	pingTimeout    = time.Second
	// serverLimit ends a statement or an open transaction that its unit has forgotten.
	serverLimit = "30000"
	// uniqueViolation is the SQLSTATE of a second row with the same key.
	uniqueViolation = "23505"
)

// passing are the classes of SQLSTATE that describe the state of the server and not a defect of the
// statement: connection lost, resources exhausted, shut down, transactions in each other's way.
var passing = []string{"08", "40", "53", "57", "58"}

// Store is the database of a unit.
type Store struct {
	pool      *pgxpool.Pool
	catalogue *problem.Catalogue
	telemetry *telemetry.Reporter
	failure   string
}

// Open connects to the database and brings its schema to the version of the program. The unit waits
// at its start until the database can be reached; without it, the unit is not ready. The failure is
// the reason callers get when the database fails, e.g. halted.log; empty means unavailable.provider.
// Parts are the tables of libraries that the unit uses.
func Open(
	ctx context.Context, base *unit.Base, migrations fs.FS, failure string, parts ...Part,
) (*Store, error) {
	if failure == "" {
		failure = "unavailable.provider"
	}
	settings, err := configure(base)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, settings)
	if err != nil {
		return nil, fmt.Errorf("prepare database connections: %w", err)
	}
	opened := &Store{pool: pool, catalogue: base.Catalogue, telemetry: base.Telemetry, failure: failure}
	err = base.Await(ctx, "database", func(ctx context.Context) error { return opened.explain(opened.ping(ctx)) })
	if err != nil {
		pool.Close()
		return nil, err
	}
	if err := opened.migrate(ctx, migrations, parts); err != nil {
		pool.Close()
		return nil, err
	}
	base.Health.Add("database", func() error { return opened.ping(ctx) })
	opened.measure()
	base.Go("database", func(ctx context.Context) error {
		<-ctx.Done()
		pool.Close()
		return nil
	})
	return opened, nil
}

// measure reports how many connections are in use, and how many there can be: when both are the same,
// requests wait for the database.
func (s *Store) measure() {
	connections := s.telemetry.Gauge("database.connections", "{connection}", telemetry.Kind)
	s.telemetry.Before(func() {
		state := s.pool.Stat()
		connections.Set(float64(state.AcquiredConns()), "in_use")
		connections.Set(float64(state.MaxConns()), "limit")
	})
}

// Telemetry returns what the unit reports with, for the packages that work with the database.
func (s *Store) Telemetry() *telemetry.Reporter { return s.telemetry }

// configure reads the settings of the connection. Nothing comes from the variables that PostgreSQL
// clients read by themselves.
func configure(base *unit.Base) (*pgxpool.Config, error) {
	address := base.Settings.Endpoint("DATABASE_ADDRESS")
	name, user := base.Settings.Text("DATABASE_NAME"), base.Settings.Text("DATABASE_USER")
	password := strings.TrimSpace(string(base.Settings.File("DATABASE_PASSWORD_FILE")))
	server := base.Settings.Optional("DATABASE_SERVER", "k18-database")
	connections := base.Settings.Number("DATABASE_CONNECTIONS", 10, 1, 200)
	if err := base.Settings.Err(); err != nil {
		return nil, err
	}
	settings, err := pgxpool.ParseConfig("sslmode=disable")
	if err != nil {
		return nil, fmt.Errorf("prepare database settings: %w", err)
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("database address: %w", err)
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return nil, errors.New("the port of the database address is not a number")
	}
	connection := settings.ConnConfig
	connection.Host, connection.Port, connection.Fallbacks = host, uint16(number), nil
	connection.Database, connection.User, connection.Password = name, user, password
	connection.TLSConfig = base.Identity.ClientTLS(server)
	// The binding of the password to the channel uses the hash of the certificate's signature, which
	// ML-DSA does not have (RFC 5929). Both sides are known by their certificates already.
	connection.ChannelBinding = "disable"
	connection.ConnectTimeout = connectTimeout
	connection.RuntimeParams = map[string]string{
		"application_name": base.Name.Component, "timezone": "UTC",
		"statement_timeout": serverLimit, "idle_in_transaction_session_timeout": serverLimit,
	}
	settings.MaxConns = int32(connections) //nolint:gosec // at most 200 by the setting above
	// A connection lives shorter than a certificate, so that a revoked one does not stay in use.
	settings.MaxConnLifetime = time.Hour
	return settings, nil
}

// ping asks the database for a sign of life.
func (s *Store) ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout+connectTimeout)
	defer cancel()
	return s.pool.Ping(ctx)
}

// Read runs work on one unchanging state of the database.
func (s *Store) Read(ctx context.Context, work func(tx pgx.Tx) error) error {
	return s.run(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, work)
}

// Write runs work in a transaction that is committed when work returns no error.
func (s *Store) Write(ctx context.Context, work func(tx pgx.Tx) error) error {
	return s.run(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, work)
}

// run runs work in a transaction. Errors of the work come back unchanged; those of the database
// become problems of the unit's catalogue.
func (s *Store) run(ctx context.Context, options pgx.TxOptions, work func(tx pgx.Tx) error) error {
	return s.explain(pgx.BeginTxFunc(ctx, s.pool, options, work))
}

// explain turns an error of the database into a problem: the unit's reason when the database cannot
// answer, otherwise a defect of the unit.
func (s *Store) explain(err error) error {
	if err == nil {
		return nil
	}
	if _, known := problem.As(err); known {
		return err
	}
	var refused *pgconn.PgError
	switch {
	case errors.As(err, &refused):
		for _, class := range passing {
			if strings.HasPrefix(refused.Code, class) {
				return s.catalogue.New(s.failure, problem.WithCause(err))
			}
		}
		return s.catalogue.New("internal.unexpected", problem.WithCause(err))
	case isTransport(err):
		return s.catalogue.New(s.failure, problem.WithCause(err))
	}
	return err
}

// isTransport reports whether the database could not be reached or did not answer in time.
func isTransport(err error) bool {
	var network net.Error
	var connect *pgconn.ConnectError
	return errors.As(err, &network) || errors.As(err, &connect) || pgconn.Timeout(err) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, net.ErrClosed)
}

// Repeats reports whether an error says that a row with the same key exists, by the name of the
// constraint. An empty name means any.
func Repeats(err error, constraint string) bool {
	var refused *pgconn.PgError
	return errors.As(err, &refused) && refused.Code == uniqueViolation &&
		(constraint == "" || refused.ConstraintName == constraint)
}
