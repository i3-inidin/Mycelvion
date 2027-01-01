// Tests of what the administrator of the transport makes, and of what it leaves alone.

package events_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

const setup = "k18-setup"

// states returns what Prepare said about each item.
func states(items []transport.Item) map[string]transport.State {
	found := map[string]transport.State{}
	for _, item := range items {
		found[item.Name] = item.State
	}
	return found
}

func TestPrepareMakesOnlyWhatIsMissing(t *testing.T) {
	server := eventstest.Start(t, servicetest.New(t), acceptor, halt)
	stream, units := server.Connect(t, setup), []transport.Unit{acceptor, halt}
	place := "consumer " + transport.Durable("k14-halt", checkpoints) + " of stream k13"

	items, err := transport.Prepare(t.Context(), stream, units, eventstest.Limits())
	if err != nil {
		t.Fatal(err)
	}
	wrong := func(item transport.Item) bool { return item.State != transport.Right }
	if len(items) != 3 || slices.ContainsFunc(items, wrong) {
		t.Errorf("the second time: %v", items)
	}

	if err := stream.DeleteConsumer(t.Context(), "k13", transport.Durable("k14-halt", checkpoints)); err != nil {
		t.Fatal(err)
	}
	if items, err = transport.Prepare(t.Context(), stream, units, eventstest.Limits()); err != nil {
		t.Fatal(err)
	}
	if found := states(items); found[place] != transport.Made || found["stream k13"] != transport.Right {
		t.Errorf("without the consumer: %v", items)
	}
}

func TestPrepareLeavesAloneWhatIsDifferent(t *testing.T) {
	server := eventstest.Start(t, servicetest.New(t), acceptor)
	stream := server.Connect(t, setup)
	other := eventstest.Limits()
	other.Retention = 2 * time.Hour
	items, err := transport.Prepare(t.Context(), stream, []transport.Unit{acceptor}, other)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].State != transport.Different || len(items[0].Differences) != 1 ||
		!strings.Contains(items[0].String(), "MaxAge is 168h0m0s, not 2h0m0s") {
		t.Errorf("another retention: %v", items)
	}
	found, err := stream.Stream(t.Context(), "k13")
	if err != nil {
		t.Fatal(err)
	}
	if kept := found.CachedInfo().Config.MaxAge; kept != eventstest.Limits().Retention {
		t.Errorf("the stream now keeps its events for %s", kept)
	}
}

func TestPrepareNamesWhatNoUnitNeeds(t *testing.T) {
	server := eventstest.Start(t, servicetest.New(t), acceptor, halt)
	stream := server.Connect(t, setup)
	// The next release has no unit any more that follows or publishes what K14 did.
	items, err := transport.Prepare(t.Context(), stream, []transport.Unit{acceptor}, eventstest.Limits())
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{
		"stream k13: right",
		"consumer " + transport.Durable("k14-halt", checkpoints) +
			" of stream k13: different (no unit of this release needs it)",
		"stream k14: different (no unit of this release needs it)",
	}
	said := make([]string, len(items))
	for index, item := range items {
		said[index] = item.String()
	}
	if !slices.Equal(said, expected) {
		t.Errorf("without K14: %q", said)
	}
	if _, err := stream.Consumer(t.Context(), "k13", transport.Durable("k14-halt", checkpoints)); err != nil {
		t.Errorf("the consumer has gone: %v", err)
	}
}

func TestPrepareSaysThatTheRightIsMissing(t *testing.T) {
	server := eventstest.Start(t, servicetest.New(t), acceptor)
	stream := server.Connect(t, "k13-acceptor")
	items, err := transport.Prepare(t.Context(), stream, []transport.Unit{acceptor}, eventstest.Limits())
	if !errors.Is(err, nats.ErrPermissionViolation) || len(items) != 0 {
		t.Errorf("items %v, error %v", items, err)
	}
}
