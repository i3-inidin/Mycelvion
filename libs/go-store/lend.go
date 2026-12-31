// The database of a program that is not ours. The program speaks the protocol of PostgreSQL with its
// companion, which signs in at the server in its place (K18 LLD 5.1). So it gets neither the certificate
// nor the password, and needs no TLS that it does not know.

package store

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

const (
	// programConnections is how many connections a program gets when no setting says otherwise. Such a
	// program often has a pool for each of its parts.
	programConnections = 50
	// beginTime bounds the time in which a connection of a program comes about, signInTime the part of it
	// that the server has, and beginSize the first message.
	beginTime  = 15 * time.Second
	signInTime = 10 * time.Second
	beginSize  = 10_000
	// awayCheck is how often the server looks whether somebody still waits for a statement, in milliseconds.
	awayCheck = "10000"
	// schemaLock lets one connection at a time make a schema.
	schemaLock = migrationLock + 1
)

// What the first message of a connection can say instead of the version of the protocol.
const (
	wantsToCancel = 80877102
	wantsTLS      = 80877103
	wantsGSS      = 80877104
)

// programDatabase is the form of the names under which a program may ask for its database.
var programDatabase = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// refusal is an answer of the companion in the place of the server, with a code of PostgreSQL. The cause
// is only for the log.
type refusal struct {
	code, text string
	cause      error
}

func (r *refusal) Error() string {
	if r.cause == nil {
		return r.text
	}
	return r.text + ": " + r.cause.Error()
}

// lender gives the connections of a unit to its program.
type lender struct {
	settings *pgx.ConnConfig
	places   chan struct{}
	log      *slog.Logger

	mu sync.Mutex
	// failure is why the server gave the program no connection the last time, nil when it did.
	failure error
}

// Lend gives the database of a unit to a program that is not ours, which connects to the listener without
// a password. Every name of a database that the program asks for is a schema of its own in the one
// database of the unit; the first connection makes it. Whoever reaches the listener has the whole
// database, so the caller makes sure that only the program does.
func Lend(base *unit.Base, listener net.Listener) error {
	settings, err := configure(base, programConnections)
	if err != nil {
		return errors.Join(err, listener.Close())
	}
	// The limits that a unit of ours has for its statements are not those of a program.
	delete(settings.ConnConfig.RuntimeParams, "statement_timeout")
	settings.ConnConfig.RuntimeParams["client_connection_check_interval"] = awayCheck
	made := &lender{settings: settings.ConnConfig, places: make(chan struct{}, settings.MaxConns), log: base.Log}
	server := serverOf(base)
	base.Health.Add("database", func() error {
		if err := made.works(); err != nil {
			return base.Catalogue.New("unavailable.provider", problem.WithProvider(server), problem.WithCause(err))
		}
		return nil
	})
	connections := base.Telemetry.Gauge("database.connections", "{connection}", telemetry.Kind)
	base.Telemetry.Before(func() {
		connections.Set(float64(len(made.places)), "in_use")
		connections.Set(float64(cap(made.places)), "limit")
	})
	base.Go("database", func(ctx context.Context) error { return made.serve(ctx, listener) })
	return nil
}

// serve takes connections of the program until the unit ends, and ends them all then.
func (l *lender) serve(ctx context.Context, listener net.Listener) error {
	defer context.AfterFunc(ctx, func() { _ = listener.Close() })()
	var open sync.WaitGroup
	defer open.Wait()
	for {
		program, err := listener.Accept()
		if err != nil {
			return fmt.Errorf("take a connection of the program: %w", err)
		}
		open.Go(func() { l.lend(ctx, program) })
	}
}

// lend carries one connection of the program until one side ends it.
func (l *lender) lend(ctx context.Context, program net.Conn) {
	defer func() { _ = program.Close() }()
	defer context.AfterFunc(ctx, func() { _ = program.Close() })()
	wanted, err := greet(program)
	if err != nil {
		l.refuse(program, err)
		return
	}
	select {
	case l.places <- struct{}{}:
		defer func() { <-l.places }()
	default:
		l.refuse(program, &refusal{code: "53300", text: "all connections of the program are in use"})
		return
	}
	server, err := l.connect(ctx, wanted)
	if err != nil {
		l.refuse(program, err)
		return
	}
	if err := welcome(program, server.ParameterStatuses); err != nil {
		l.refuse(program, errors.Join(err, server.Conn.Close()))
		return
	}
	carry(program, server.Conn)
}

// greet hears what the program wants until that is a connection to a database with a name that can be one
// of a schema, and returns what the program says about it. It offers no TLS, because nobody else is on the
// way between the two.
func greet(program net.Conn) (map[string]string, error) {
	if err := program.SetDeadline(time.Now().Add(beginTime)); err != nil {
		return nil, err
	}
	for range 3 {
		message, err := first(program)
		if err != nil {
			return nil, err
		}
		switch binary.BigEndian.Uint32(message) {
		case wantsTLS, wantsGSS:
			if _, err := program.Write([]byte("N")); err != nil {
				return nil, err
			}
		case wantsToCancel:
			// The program gets no key with which it could end a statement of another connection. When it
			// leaves its own, the server ends the statement (awayCheck).
			return nil, errors.New("the program wants to end a statement of another connection")
		default:
			var begin pgproto3.StartupMessage
			if err := begin.Decode(message); err != nil {
				return nil, err
			}
			name := begin.Parameters["database"]
			if !programDatabase.MatchString(name) || strings.HasPrefix(name, "pg_") {
				return nil, &refusal{code: "3D000", text: "no database of a program can have this name"}
			}
			return begin.Parameters, nil
		}
	}
	return nil, errors.New("the program does not begin a connection")
}

// first reads the first message of a connection, the only one without a type.
func first(program io.Reader) ([]byte, error) {
	var length [4]byte
	if _, err := io.ReadFull(program, length[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(length[:])
	if size < 8 || size > beginSize {
		return nil, errors.New("the program does not speak the protocol of PostgreSQL")
	}
	message := make([]byte, size-4)
	_, err := io.ReadFull(program, message)
	return message, err
}

// connect signs in at the server and makes the schema that the program knows as a database.
func (l *lender) connect(ctx context.Context, wanted map[string]string) (*pgconn.HijackedConn, error) {
	name, settings := wanted["database"], l.settings.Config.Copy()
	for parameter, value := range wanted {
		if parameter != "user" && parameter != "database" && parameter != "replication" {
			settings.RuntimeParams[parameter] = value
		}
	}
	settings.RuntimeParams["search_path"] = name
	ctx, cancel := context.WithTimeout(ctx, signInTime)
	defer cancel()
	connection, err := pgconn.ConnectConfig(ctx, settings)
	if err == nil {
		err = enter(ctx, connection, name)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.failure = err
	if err != nil {
		return nil, &refusal{"08006", "the database does not answer", err}
	}
	return connection.Hijack()
}

// enter makes the schema that the program knows as a database, if it is not there, and leaves nothing
// unread on the connection. Without success it ends the connection.
func enter(ctx context.Context, connection *pgconn.PgConn, name string) error {
	statement := fmt.Sprintf("SELECT pg_advisory_xact_lock(%d); CREATE SCHEMA IF NOT EXISTS %s",
		schemaLock, pgx.Identifier{name}.Sanitize())
	_, err := connection.Exec(ctx, statement).ReadAll()
	if err == nil {
		err = connection.SyncConn(ctx)
	}
	if err == nil {
		return nil
	}
	return errors.Join(fmt.Errorf("open the schema %s: %w", name, err), connection.Close(ctx))
}

// works returns why the program did not get its last connection, nil when it did.
func (l *lender) works() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.failure
}

// refuse leaves in the log why the program gets no connection. The program learns it in the words of
// PostgreSQL, if it speaks them.
func (l *lender) refuse(program io.ReadWriter, err error) {
	l.log.Warn("no connection for the program", "error", err)
	known, isRefusal := errors.AsType[*refusal](err)
	if !isRefusal {
		return
	}
	err = send(program, &pgproto3.ErrorResponse{
		Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: known.code, Message: known.text,
	})
	if err != nil {
		l.log.Info("answer not received", "error", err)
	}
}

// welcome tells the program that it is signed in, and what the server says about itself.
func welcome(program net.Conn, statuses map[string]string) error {
	messages := []pgproto3.BackendMessage{&pgproto3.AuthenticationOk{}}
	for name, value := range statuses {
		messages = append(messages, &pgproto3.ParameterStatus{Name: name, Value: value})
	}
	if err := send(program, append(messages, &pgproto3.ReadyForQuery{TxStatus: 'I'})...); err != nil {
		return err
	}
	return program.SetDeadline(time.Time{})
}

// send writes messages of a server to the program.
func send(program io.ReadWriter, messages ...pgproto3.BackendMessage) error {
	server := pgproto3.NewBackend(program, program)
	for _, each := range messages {
		server.Send(each)
	}
	return server.Flush()
}

// carry passes on what both sides say until one of them ends the connection.
func carry(program, server net.Conn) {
	var both sync.WaitGroup
	pass := func(to, from net.Conn) {
		_, _ = io.Copy(to, from)
		_, _ = program.Close(), server.Close()
	}
	both.Go(func() { pass(server, program) })
	both.Go(func() { pass(program, server) })
	both.Wait()
}
