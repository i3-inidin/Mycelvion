// Tests of order, repetition and concurrency of an outbox with a real PostgreSQL server.

package outbox_test

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// receiver keeps what a relay sends and fails as long as it is told to.
type receiver struct {
	mu      sync.Mutex
	got     []string
	failure error
}

func (r *receiver) take(_ context.Context, message outbox.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failure != nil {
		return r.failure
	}
	r.got = append(r.got, message.Kind+string(message.Content))
	return nil
}

func (r *receiver) fail(reason error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failure = reason
}

// put writes messages with the given contents, each in its own transaction.
func put(t *testing.T, to *store.Store, contents ...string) {
	t.Helper()
	for _, content := range contents {
		err := to.Write(t.Context(), func(tx pgx.Tx) error {
			return outbox.Put(t.Context(), tx, outbox.Message{ID: wire.NewID(), Kind: "k", Content: []byte(content)})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestMessagesLeaveInOrderAndWaitAfterAFailure(t *testing.T) {
	opened, to := storetest.Open(t, servicetest.New(t), nil), &receiver{}
	relay := outbox.NewRelay(opened, slog.New(slog.DiscardHandler), to.take)
	put(t, opened, "1", "2")
	if err := relay.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	to.fail(errors.New("no answer"))
	put(t, opened, "3", "4")
	if err := relay.Flush(t.Context()); err == nil || relay.Waiting() == nil {
		t.Errorf("a failure gives %v and is reported as %v", err, relay.Waiting())
	}
	to.fail(nil)
	if err := relay.Flush(t.Context()); err != nil || relay.Waiting() != nil {
		t.Errorf("after the failure %v, reported %v", err, relay.Waiting())
	}
	if order := strings.Join(to.got, " "); order != "k1 k2 k3 k4" {
		t.Errorf("sent %s", order)
	}
}

func TestTheAgeOfWaitingMessagesIsReported(t *testing.T) {
	installation := servicetest.New(t)
	collector, settings := installation.StartCollector()
	maps.Copy(settings, storetest.Settings(t, installation))
	opened, err := storetest.OpenWith(t, installation, settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	collector.Await(t, "k09", "mycelvion.k09.database.connections", `"in_use"`, `"limit"`)
	to := &receiver{failure: errors.New("no answer")}
	relay := outbox.NewRelay(opened, slog.New(slog.DiscardHandler), to.take)
	put(t, opened, "1")
	if err := relay.Flush(t.Context()); err == nil {
		t.Error("a message that nobody takes is gone")
	}
	collector.Await(t, "k09", "mycelvion.k09.outbox.age", `"all"`)
}

func TestAMessageOfAFailedTransactionIsNeverSent(t *testing.T) {
	opened, to := storetest.Open(t, servicetest.New(t), nil), &receiver{}
	refusal := errors.New("the change is refused")
	err := opened.Write(t.Context(), func(tx pgx.Tx) error {
		message := outbox.Message{ID: wire.NewID(), Kind: "k", Content: []byte("1")}
		return errors.Join(outbox.Put(t.Context(), tx, message), refusal)
	})
	if !errors.Is(err, refusal) {
		t.Fatal(err)
	}
	relay := outbox.NewRelay(opened, slog.New(slog.DiscardHandler), to.take)
	if err := relay.Flush(t.Context()); err != nil || len(to.got) != 0 {
		t.Errorf("sent %v, %v", to.got, err)
	}
}

func TestTheNextMessageExistsExactlyWhenTheFirstIsGone(t *testing.T) {
	opened, to := storetest.Open(t, servicetest.New(t), nil), &receiver{}
	log, refused := slog.New(slog.DiscardHandler), "2"
	first := outbox.NewStep(opened, log, "k", func(ctx context.Context, tx pgx.Tx, message outbox.Message) error {
		next := outbox.Message{ID: wire.NewID(), Kind: "next", Content: message.Content}
		if err := outbox.Put(ctx, tx, next); err != nil || string(message.Content) != refused {
			return err
		}
		return errors.New("refused after the next message is written")
	})
	second := outbox.NewStep(opened, log, "next", func(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
		return to.take(ctx, message)
	})
	put(t, opened, "1", "2")
	if err := first.Flush(t.Context()); err == nil || first.Waiting() == nil {
		t.Errorf("a failure gives %v and is reported as %v", err, first.Waiting())
	}
	if err := second.Flush(t.Context()); err != nil || strings.Join(to.got, " ") != "next1" {
		t.Errorf("while the first step fails, the second one sends %v, %v", to.got, err)
	}
	if since := waitsSince(t, opened, "k"); since.IsZero() {
		t.Error("the refused message is gone")
	}
	refused = ""
	if err := errors.Join(first.Flush(t.Context()), second.Flush(t.Context())); err != nil {
		t.Fatal(err)
	}
	if order := strings.Join(to.got, " "); order != "next1 next2" || !waitsSince(t, opened, "k").IsZero() {
		t.Errorf("sent %s", order)
	}
}

// waitsSince returns since when the oldest message of a kind waits.
func waitsSince(t *testing.T, from *store.Store, kind string) time.Time {
	t.Helper()
	var since time.Time
	err := from.Read(t.Context(), func(tx pgx.Tx) (err error) {
		since, err = outbox.Since(t.Context(), tx, kind)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return since
}

func TestTwoInstancesSendEveryMessageOnce(t *testing.T) {
	installation, to := servicetest.New(t), &receiver{}
	settings := storetest.Settings(t, installation)
	var instances sync.WaitGroup
	contents := make([]string, 250)
	for index := range contents {
		contents[index] = strconv.Itoa(index)
	}
	first, err := storetest.OpenWith(t, installation, settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := storetest.OpenWith(t, installation, settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	put(t, first, contents...)
	for _, each := range []*store.Store{first, second} {
		relay := outbox.NewRelay(each, slog.New(slog.DiscardHandler), to.take)
		instances.Go(func() {
			if err := relay.Flush(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	instances.Wait()
	if sent := strings.ReplaceAll(strings.Join(to.got, " "), "k", ""); sent != strings.Join(contents, " ") {
		t.Errorf("%d messages, %.200s", len(to.got), sent)
	}
}
