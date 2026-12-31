// Tests with a server that says nothing any more.

package store_test

import (
	"context"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
)

const (
	// places is how many connections a store has at most without a setting.
	places = 10
	// rested is long enough for a connection that it is asked for a sign of life.
	rested = 1200 * time.Millisecond
	// gone and hung are the bounds of the README for a server that has vanished and for one that hangs, with
	// a second for the machine of the test.
	gone = 5 * time.Second
	hung = 8 * time.Second
)

// together runs work several times at the same time.
func together(times int, work func()) {
	var group sync.WaitGroup
	for range times {
		group.Go(work)
	}
	group.Wait()
}

// fill lets the store use all its connections at the same time and then rest.
func fill(t *testing.T, opened *store.Store) {
	t.Helper()
	var all sync.WaitGroup
	all.Add(places)
	together(places, func() {
		err := opened.Read(t.Context(), func(pgx.Tx) error {
			all.Done()
			all.Wait()
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	})
	if t.Failed() {
		t.FailNow()
	}
	time.Sleep(rested)
}

// refused checks that work ends with the reason of the unit, and in time.
func refused(t *testing.T, what string, within time.Duration, work func() error) {
	t.Helper()
	began := time.Now()
	err := work()
	if took := time.Since(began); took > within {
		t.Errorf("%s: an answer only after %s", what, took)
	}
	if found, isProblem := problem.As(err); !isProblem || found.Code != "k09.unavailable.provider" {
		t.Errorf("%s: %v", what, err)
	}
}

// sleep returns work that takes a while at the server.
func sleep(ctx context.Context, seconds int) func(pgx.Tx) error {
	return func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "SELECT pg_sleep($1)", seconds)
		return err
	}
}

func TestAServerThatVanishesIsNoticed(t *testing.T) {
	installation := servicetest.New(t)
	settings := storetest.Settings(t, installation)
	vanish := storetest.Vanishing(t, settings)
	opened, err := storetest.OpenWith(t, installation, settings, schema(note))
	if err != nil {
		t.Fatal(err)
	}
	fill(t, opened)
	ctx := t.Context()
	var under sync.WaitGroup
	begun, over := make(chan struct{}), make(chan struct{})
	under.Go(func() {
		refused(t, "a statement under way", gone+rested, func() error {
			return opened.Write(ctx, func(tx pgx.Tx) error {
				close(begun)
				return sleep(ctx, 25)(tx)
			})
		})
	})
	under.Go(func() {
		err := opened.Write(ctx, func(tx pgx.Tx) error {
			<-over
			refusedAt := time.Now()
			err := add(ctx, 1)(tx)
			if took := time.Since(refusedAt); took > gone {
				t.Errorf("a statement after the end: an answer only after %s", took)
			}
			return err
		})
		if err == nil {
			t.Error("a statement reaches a server that is not there")
		}
	})
	<-begun
	time.Sleep(rested / 2)
	vanish()
	close(over)
	together(places-2, func() { // two have a statement or a transaction under way
		refused(t, "a rested connection", gone, func() error { return opened.Write(ctx, add(ctx, 1)) })
	})
	under.Wait()
}

func TestAServerThatHangsIsNoticed(t *testing.T) {
	installation := servicetest.New(t)
	settings := storetest.Settings(t, installation)
	between := listen(t, settings["DATABASE_ADDRESS"])
	settings["DATABASE_ADDRESS"] = between.listener.Addr().String()
	opened, err := storetest.OpenWith(t, installation, settings, schema(note))
	if err != nil {
		t.Fatal(err)
	}
	fill(t, opened)
	between.hang(true)
	ctx := t.Context()
	// All connections turn out to be dead at the same time. The next ones must not wait until each of them
	// has said goodbye.
	for range 2 {
		together(places, func() {
			refused(t, "a server that hangs", hung, func() error { return opened.Write(ctx, add(ctx, 1)) })
		})
	}
	between.hang(false)
	began := time.Now()
	if err := opened.Write(ctx, add(ctx, 1)); err != nil || time.Since(began) > 2*time.Second {
		t.Errorf("the server is back, and work ends after %s with %v", time.Since(began), err)
	}
}

// Whoever waits for a free connection or for a long statement is not cut off: the server lives.
func TestSlowWorkIsNotSilence(t *testing.T) {
	installation := servicetest.New(t)
	settings := storetest.Settings(t, installation)
	settings["DATABASE_CONNECTIONS"] = "1"
	opened, err := storetest.OpenWith(t, installation, settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	var both sync.WaitGroup
	for range 2 {
		both.Go(func() {
			if err := opened.Read(t.Context(), sleep(t.Context(), 5)); err != nil {
				t.Error(err)
			}
		})
	}
	both.Wait()
}

// relay stands between a store and its server. While it hangs, it takes everything and passes on nothing;
// what was connected then never works again.
type relay struct {
	listener net.Listener
	server   string

	mu    sync.Mutex
	hangs bool
	// round changes whenever the relay begins to hang.
	round int
}

// listen starts a relay.
func listen(t *testing.T, server string) *relay {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	made := &relay{listener: listener, server: server}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			go made.carry(client)
		}
	}()
	return made
}

// hang lets the relay hang or go on.
func (r *relay) hang(hangs bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hangs = hangs
	if hangs {
		r.round++
	}
}

// state returns whether the relay hangs, and how often it has begun to.
func (r *relay) state() (hangs bool, round int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hangs, r.round
}

// carry passes on what both sides say until one of them ends the connection.
func (r *relay) carry(client net.Conn) {
	defer func() { _ = client.Close() }()
	hangs, round := r.state()
	if hangs {
		_, _ = io.Copy(io.Discard, client)
		return
	}
	server, err := net.Dial("tcp", r.server)
	if err != nil {
		return
	}
	defer func() { _ = server.Close() }()
	go func() { _, _ = io.Copy(&gate{client, r, round}, server) }()
	_, _ = io.Copy(&gate{server, r, round}, client)
}

// gate passes on what is written to it until the relay has begun to hang.
type gate struct {
	to    io.Writer
	of    *relay
	round int
}

// Write implements io.Writer.
func (g *gate) Write(data []byte) (int, error) {
	if _, round := g.of.state(); round != g.round {
		return len(data), nil
	}
	return g.to.Write(data)
}
