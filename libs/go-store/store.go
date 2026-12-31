// Package store connects a unit with its own PostgreSQL database: TLS 1.3 with the certificates of
// the installation, a schema that belongs to the program, and transactions that end with the request.
package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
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
	// lifeTimeout bounds how long the health of the unit waits for a sign of life.
	lifeTimeout = 6 * time.Second
	// unitConnections is how many connections a unit uses when no setting says otherwise.
	unitConnections = 10
	// lastTimeout bounds what is done at the end of a unit.
	lastTimeout = 5 * time.Second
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
	// failure is the reason callers get when the server fails, whose certificate has the name server.
	failure, server string
	// report tells the health of the unit whether the database answers.
	report func(health *unit.Health, name string, answers func() error)
	// parts are the libraries with tables in this database.
	parts []Part

	mu   sync.Mutex
	last []func(ctx context.Context) error
}

// Option changes how a unit uses its database: Dispensable, or a Part for the tables of a library.
type Option interface{ set(opened *Store) }

// setting is an Option that is only a change of the store.
type setting func(opened *Store)

func (s setting) set(opened *Store) { s(opened) }

// Dispensable is for a unit that does its work from memory and goes on without its database: an outage
// is a notice in the health report then, and the unit stays ready. It waits for the database at its
// start all the same.
var Dispensable Option = setting(func(opened *Store) { opened.report = (*unit.Health).AddNotice })

// Open connects to the database and brings its schema to the version of the program. The unit waits
// at its start until the database can be reached; without it, the unit is not ready, unless an option
// says otherwise. The failure is the reason callers get when the database fails, e.g. halted.log;
// empty means unavailable.provider. A library with tables in this database gives them as an option.
func Open(
	ctx context.Context, base *unit.Base, migrations fs.FS, failure string, options ...Option,
) (*Store, error) {
	if failure == "" {
		failure = "unavailable.provider"
	}
	settings, err := configure(base, unitConnections)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, settings)
	if err != nil {
		return nil, fmt.Errorf("prepare database connections: %w", err)
	}
	opened := &Store{
		pool: pool, catalogue: base.Catalogue, telemetry: base.Telemetry, failure: failure,
		server: serverOf(base), report: (*unit.Health).Add,
	}
	for _, option := range options {
		option.set(opened)
	}
	answers := func(ctx context.Context) error { return opened.explain(opened.ping(ctx)) }
	err = base.Await(ctx, "database", answers)
	if err != nil {
		pool.Close()
		return nil, err
	}
	if err := opened.migrate(ctx, migrations); err != nil {
		pool.Close()
		return nil, err
	}
	opened.report(base.Health, "database", func() error { return answers(ctx) })
	opened.measure()
	base.Go("database", func(ctx context.Context) error {
		<-ctx.Done()
		opened.end(context.WithoutCancel(ctx), base.Log)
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

// Last adds work that is done when the unit ends, before the connections close, e.g. to say that nobody
// has to wait for this instance any more. The other parts of the unit end at the same time. All work
// together has five seconds, and a unit that is killed does none of it.
func (s *Store) Last(work func(ctx context.Context) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = append(s.last, work)
}

// end does the last work and closes the connections.
func (s *Store) end(ctx context.Context, log *slog.Logger) {
	defer s.pool.Close()
	ctx, cancel := context.WithTimeout(ctx, lastTimeout)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, work := range s.last {
		if err := work(ctx); err != nil {
			log.Warn("the last work in the database failed", "error", err)
		}
	}
}

// serverOf returns the name in the certificate of the database server.
func serverOf(base *unit.Base) string {
	return base.Settings.Optional("DATABASE_SERVER", "k18-database")
}

// configure reads the settings of the connection; standard is the number of connections without a setting.
// Nothing comes from the variables that PostgreSQL clients read by themselves.
func configure(base *unit.Base, standard int) (*pgxpool.Config, error) {
	address := base.Settings.Endpoint("DATABASE_ADDRESS")
	name, user := base.Settings.Text("DATABASE_NAME"), base.Settings.Text("DATABASE_USER")
	password := strings.TrimSpace(string(base.Settings.File("DATABASE_PASSWORD_FILE")))
	server := serverOf(base)
	connections := base.Settings.Number("DATABASE_CONNECTIONS", standard, 1, 200)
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
	connection.ConnectTimeout, connection.DialFunc = connectTimeout, dialer().DialContext
	connection.RuntimeParams = map[string]string{
		"application_name": base.Name.Component, "timezone": "UTC",
		"statement_timeout": serverLimit, "idle_in_transaction_session_timeout": serverLimit,
	}
	settings.MaxConns = int32(connections) //nolint:gosec // at most 200 by the setting above
	// A connection lives shorter than a certificate, so that a revoked one does not stay in use.
	settings.MaxConnLifetime = time.Hour
	// The store itself looks whether a connection still works, with a limit (lives).
	settings.ShouldPing = func(context.Context, pgxpool.ShouldPingParams) bool { return false }
	return settings, nil
}

// ping asks the database for a sign of life.
func (s *Store) ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, lifeTimeout)
	defer cancel()
	taken, err := s.acquire(ctx)
	if err != nil {
		return err
	}
	defer s.release(ctx, taken)
	return taken.Ping(ctx)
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
	taken, err := s.acquire(ctx)
	if err != nil {
		return s.explain(err)
	}
	defer s.release(ctx, taken)
	return s.explain(pgx.BeginTxFunc(ctx, taken, options, work))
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
				return s.unavailable(err)
			}
		}
		return s.catalogue.New("internal.unexpected", problem.WithCause(err))
	case isTransport(err):
		return s.unavailable(err)
	}
	return err
}

// unavailable returns the problem of a server that cannot answer at the moment.
func (s *Store) unavailable(err error) error {
	return s.catalogue.New(s.failure, problem.WithProvider(s.server), problem.WithCause(err))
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
