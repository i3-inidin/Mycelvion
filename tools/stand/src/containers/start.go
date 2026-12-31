// The start of an installation from nothing, in the order the design demands (I-23): K22, the
// programs that are not ours, then the units, which wait for each other by themselves.

package containers

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

const (
	// programWait bounds how long a program that is not ours may take until it answers.
	programWait = 60 * time.Second
	// readyWait bounds how long it may take until every unit has heard from all others that it needs.
	readyWait = 2 * time.Minute
	// searchEngine is the full-text index of K09.
	searchEngine = "k09-search"
	// streamSize is the size of a stream; the default would reserve too much on a CI machine.
	streamSize = 16 << 20
)

// Start brings the installation up. It returns when every unit answers, which does not mean that it can
// do its work (Ready).
func (s *Stand) Start(ctx context.Context) error {
	if err := s.prepare(); err != nil {
		return err
	}
	if err := s.startSlow(ctx); err != nil {
		return err
	}
	if err := s.checkFiles(ctx); err != nil {
		return err
	}
	if err := s.compose(ctx, "up", "--detach", "--wait", Authority); err != nil {
		return err
	}
	if err := s.certify(ctx); err != nil {
		return err
	}
	if err := s.compose(ctx, "up", "--detach", databaseName, eventsName); err != nil {
		return err
	}
	if err := s.createDatabases(ctx); err != nil {
		return err
	}
	if err := s.createStreams(ctx); err != nil {
		return err
	}
	if err := s.prepareDatabases(ctx); err != nil {
		return err
	}
	if err := s.compose(ctx, "up", "--detach"); err != nil {
		return err
	}
	return errors.Join(s.await(ctx, s.installation.Units), s.awaitOutside(ctx))
}

// startSlow starts the programs that take longest and need nobody: Keycloak, and the search engine of K09.
// Together with everything else, the search engine needs up to three times as long.
func (s *Stand) startSlow(ctx context.Context) error {
	slow := []string{outside.ProviderName}
	for _, unit := range s.installation.Units {
		if unit.Workload == searchEngine {
			slow = append(slow, unit.Workload+"-program")
		}
	}
	return s.compose(ctx, append([]string{"up", "--detach"}, slow...)...)
}

// Pause ends units, as if their machines were gone, while everything else goes on.
func (s *Stand) Pause(ctx context.Context, units []installation.Unit) error {
	return s.compose(ctx, append([]string{"stop", "--timeout", "10"}, places(units)...)...)
}

// Resume starts units again after a Pause. It returns when they answer.
func (s *Stand) Resume(ctx context.Context, units []installation.Unit) error {
	if err := s.compose(ctx, append([]string{"start"}, places(units)...)...); err != nil {
		return err
	}
	return s.await(ctx, units)
}

// places returns the containers of units.
func places(units []installation.Unit) []string {
	var names []string
	for _, unit := range units {
		names = append(names, unit.Places()...)
	}
	return names
}

// await waits until units answer with the certificates of their names.
func (s *Stand) await(ctx context.Context, units []installation.Unit) error {
	own, err := s.Identity(ctx, administrator)
	if err != nil {
		return err
	}
	for _, unit := range units {
		dialer := tls.Dialer{Config: own.ClientTLS(unit.Workload)}
		for _, place := range unit.Places() {
			err := retry(ctx, programWait, func() error {
				connection, err := dialer.DialContext(ctx, "tcp", s.host(place)+":"+port)
				if err != nil {
					return err
				}
				return connection.Close()
			})
			if err != nil {
				return fmt.Errorf("%s does not answer: %w", place, err)
			}
		}
	}
	return nil
}

// Ready waits until every unit says that it can do its work. Those that cannot are in the error, with
// their reasons.
func (s *Stand) Ready(ctx context.Context) error {
	waiting := places(s.installation.Units)
	return retry(ctx, readyWait, func() error {
		reasons := make([]error, len(waiting))
		var group sync.WaitGroup
		for index, place := range waiting {
			group.Go(func() {
				if reason := s.ready(ctx, place); reason != nil {
					reasons[index] = fmt.Errorf("%s: %w", place, reason)
				}
			})
		}
		group.Wait()
		var missing []string
		for index, reason := range reasons {
			if reason != nil {
				missing = append(missing, waiting[index])
			}
		}
		waiting = missing
		return errors.Join(reasons...)
	})
}

// ready asks a unit in its container, because it tells nobody else.
func (s *Stand) ready(ctx context.Context, place string) error {
	given := []string{"compose", "--file", s.path("compose.json"), "exec", "--no-TTY", place, "/unit", "-health"}
	said, err := exec.CommandContext(ctx, "docker", given...).CombinedOutput() //nolint:gosec // only our own arguments
	if err != nil {
		return errors.New(cmp.Or(strings.TrimSpace(string(said)), err.Error()))
	}
	return nil
}

// certify gives the programs that are not ours their certificates from K22, as files they can read.
// In a real installation somebody has to do this and to renew them; no design says who yet.
func (s *Stand) certify(ctx context.Context) error {
	for _, name := range []string{databaseName, eventsName} {
		own, err := s.enrol(ctx, name, s.path("programs", name, "identity.pem"))
		if err != nil {
			return err
		}
		if err := os.WriteFile(s.path("programs", name, "anchors.pem"), own.Trust().Anchors(), 0o600); err != nil {
			return err
		}
	}
	configuration, err := transport.Configuration(transport.Server{
		Installation: Name, Administrator: administrator, Store: "/data",
		Certificate: "/run/input/identity.pem", Key: "/run/input/identity.pem", Anchor: "/run/input/anchors.pem",
	}, s.installation.Events())
	if err != nil {
		return err
	}
	return os.WriteFile(s.path("programs", eventsName, "nats.json"), configuration, 0o600)
}

// createDatabases gives every unit that asks for it a database with an owner of its own.
func (s *Stand) createDatabases(ctx context.Context) error {
	own, err := s.Identity(ctx, administrator)
	if err != nil {
		return err
	}
	password, err := os.ReadFile(s.path("programs", databaseName, "password"))
	if err != nil {
		return err
	}
	settings, err := pgx.ParseConfig("postgres://postgres@" + s.host(databaseName) + "/postgres")
	if err != nil {
		return err
	}
	settings.Password, settings.ChannelBinding = string(password), "disable"
	settings.TLSConfig, settings.Fallbacks = own.ClientTLS(databaseName), nil
	var connection *pgx.Conn
	err = retry(ctx, programWait, func() error {
		connection, err = pgx.ConnectConfig(ctx, settings)
		return err
	})
	if err != nil {
		return fmt.Errorf("the database does not answer: %w", err)
	}
	for _, unit := range s.installation.Units {
		if unit.Keeper == unit.Workload {
			err = errors.Join(err, s.createDatabase(ctx, connection, unit))
		}
	}
	return errors.Join(err, connection.Close(ctx))
}

// createDatabase makes the owner and the database of one unit.
func (s *Stand) createDatabase(ctx context.Context, connection *pgx.Conn, unit installation.Unit) error {
	password, err := os.ReadFile(s.path("database", unit.Keeper, "password"))
	if err != nil {
		return err
	}
	name := pgx.Identifier{databaseOf(unit)}.Sanitize()
	for _, statement := range []string{
		fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s'", name, password),
		fmt.Sprintf("CREATE DATABASE %s OWNER %s", name, name),
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			return fmt.Errorf("database of %s: %w", unit.Name, err)
		}
	}
	return nil
}

// databaseOf returns the name of the database that a unit works with. Its owner has the same name.
func databaseOf(unit installation.Unit) string {
	return strings.ReplaceAll(unit.Keeper, "-", "_")
}

// createStreams makes the streams and consumers of all units.
func (s *Stand) createStreams(ctx context.Context) error {
	own, err := s.Identity(ctx, administrator)
	if err != nil {
		return err
	}
	return retry(ctx, programWait, func() error {
		connection, err := transport.Dial(s.host(eventsName)+":4222", administrator, own.ClientTLS(eventsName))
		if err != nil {
			return fmt.Errorf("the event transport does not answer: %w", err)
		}
		defer connection.Close()
		streams, err := jetstream.New(connection)
		if err != nil {
			return err
		}
		limits := transport.Defaults()
		limits.Bytes = streamSize
		return transport.Prepare(ctx, streams, s.installation.Events(), limits)
	})
}

// retry repeats a step until it succeeds or the time for a program to start is over.
func retry(ctx context.Context, wait time.Duration, step func() error) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		err := step()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(500 * time.Millisecond):
		}
	}
}
