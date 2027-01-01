// Tests of calls to models that have no end in the evidence chain (K10 LLD 3.6).

package main

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/lost"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/api"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
)

// database opens the database of the unit beside it.
func (s *stage) database() *store.Store {
	s.t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		s.t.Fatal(err)
	}
	opened, err := storetest.OpenWith(s.t, s.Installation, s.settings, steps)
	if err != nil {
		s.t.Fatal(err)
	}
	return opened
}

// journal returns the way of another instance to the evidence chain.
func (s *stage) journal() journal.Lost {
	way := s.Client("k10", evidence.Provider(s.Chain.Address), nil)
	return journal.Lost{
		Calls:   journal.Calls{Chain: evidence.NewWriter("k10", way, api.Catalogue)},
		Written: evidence.NewReader(way), Problems: api.Catalogue,
	}
}

// later is the store at a time when every call so far is old enough.
type later struct{ lost.Store }

func (l later) Settled(ctx context.Context) (until, now time.Time, err error) {
	until, now, err = l.Store.Settled(ctx)
	return until, now.Add(journal.Patience + 10*time.Minute), err
}

// later returns the search of another instance at that time.
func (s *stage) later(database *store.Store) *lost.Finder[calls.Entry] {
	return lost.New(later{postgres.Settled{Database: database}}, s.journal(), journal.Patience)
}

// A call of three minutes with three providers can take 225 seconds until its last entry is written.
func TestThePatienceIsLongerThanAnyCall(t *testing.T) {
	if least := 225*time.Second + 4*time.Minute; journal.Patience < least {
		t.Errorf("a call is lost after %s, which leaves too little time for clocks that differ", journal.Patience)
	}
}

// K13 was away when the call ended. The person got an error that names the first entry, and later this one gets
// its end.
func TestACallWithoutAnEndIsClosed(t *testing.T) {
	stage := start(t)
	stage.stock()
	if _, code := stage.embed("internal", "vectors"); code != "" {
		t.Fatal(code)
	}
	stage.outlet.meanwhile(func() { stage.Chain.Fail("halted.log") })
	failure := stage.as("k05", employee).refusal()
	stage.Chain.Fail("")
	database := stage.database()
	for _, want := range []int{1, 0} {
		found, err := stage.later(database).Round(servicetest.Run(t))
		if err != nil || len(found.Closed) != want || found.Taken != nil {
			t.Errorf("found %+v, not %d calls, %v", found, want, err)
		}
		// A restored database looks again at calls that have their end.
		if err := database.Write(t.Context(), func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), "UPDATE settled SET known = known - interval '1 hour'")
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	written := stage.Chain.Entries("f.model")
	if len(written) != 4 {
		t.Fatalf("entries %+v", written)
	}
	before, end := decode[calls.Entry](t, written[2].Fields), decode[calls.Entry](t, written[3].Fields)
	expected := calls.Entry{
		Model: "home", Provider: before.Provider, Task: before.Task, DataClass: "internal", Rules: before.Rules,
		Result: "stopped", RefersTo: failure.Evidence.Form(), Reason: "k10.internal.lost", Prompt: before.Prompt,
	}
	if !reflect.DeepEqual(end, expected) || before.Provider == "" || before.Prompt == "" {
		t.Errorf("the end is %+v, expected %+v", end, expected)
	}
	if written[3].Run != written[2].Run || written[3].Principal != "" {
		t.Errorf("the end %+v of %+v", written[3], written[2])
	}
	stage.late(written[2].Run, end)
}

// late lets an instance that stood still for long say after all that the model has answered. K13 does not take
// that, so the instance gives no answer to anybody.
func (s *stage) late(run wire.ID, closed calls.Entry) {
	s.t.Helper()
	call := callctx.NewCall("operations")
	call.Run = run
	ctx, end := callctx.With(s.t.Context(), call)
	defer end()
	closed.Result, closed.Reason = "complete", ""
	_, err := s.journal().Calls.End(ctx, []calls.Entry{closed}, nil)
	if received, _ := client.Received(err); received == nil || !received.HasReason("conflict.idempotency") {
		s.t.Errorf("a second end of the call gets %v", err)
	}
}

// Another unit of K10, which talks to providers, cannot say that a call has begun or ended. The unit names the
// entry at which it has stopped.
func TestACallBySomebodyElseStopsTheSearch(t *testing.T) {
	stage := start(t)
	stage.stock()
	if _, code := stage.embed("internal", "vectors"); code != "" {
		t.Fatal(code)
	}
	forged, _ := stage.only()
	forged.Source = "k10-adapter"
	stage.Chain.Forge(t, forged)
	finder := stage.later(stage.database())
	found, err := finder.Round(servicetest.Run(t))
	if len(found.Closed) != 0 || !errors.Is(err, evidence.ErrWriter) || !errors.Is(finder.Fault(), evidence.ErrWriter) {
		t.Errorf("found %+v, %v, and the notice is %v", found, err, finder.Fault())
	}
}
