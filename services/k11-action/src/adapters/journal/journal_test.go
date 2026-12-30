package journal_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/api"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// bus makes the events of the contract and hands over what is published.
type bus struct{ published chan events.Event }

func (b *bus) New(id wire.ID, kind string, data any) (events.Event, error) {
	return events.New(api.Events, "k11", id, kind, data)
}

func (b *bus) Publish(_ context.Context, event events.Event) error {
	b.published <- event
	return nil
}

// next returns the next event that is published.
func (b *bus) next(t *testing.T) events.Event {
	t.Helper()
	select {
	case event := <-b.published:
		return event
	case <-time.After(10 * time.Second):
		t.Fatal("no event")
		return events.Event{}
	}
}

// start returns a journal that sends its events, and its database.
func start(t *testing.T) (*journal.Journal, *store.Store, *bus) {
	t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	var made *journal.Journal
	var database *store.Store
	installation, told := servicetest.New(t), &bus{make(chan events.Event, 10)}
	_, err = unittest.Run(t, installation, "k11", storetest.Settings(t, installation),
		func(ctx context.Context, base *unit.Base) (err error) {
			if database, err = store.Open(ctx, base, steps, ""); err != nil {
				return err
			}
			made = journal.New(database, told, base.Log)
			made.Attach(base)
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	return made, database, told
}

// noon is when the referral of these tests expires.
var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// waiting returns a referral that waits for a person.
func waiting() referral.Referral {
	return referral.Referral{
		ID: wire.NewID(), Declaration: wire.NewID(), Run: wire.NewID(), State: referral.Pending,
		Bound: referral.Bound{Area: "finance", Action: "payment.approve"}, Expires: noon,
	}
}

func TestEventsFollowTheirChange(t *testing.T) {
	made, database, told := start(t)
	ctx, about := t.Context(), waiting()
	byAgent := declaration.Declaration{ID: wire.NewID(), Acting: "a-01h2xcejqtf2nbrexx3vqjhp51", Action: "mail.send"}
	byAgent.Decision.Rules = []string{"baseline.text.account-number@1"}
	byAgent.Decision.Evidence = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256(nil)}
	byPerson := byAgent
	byPerson.ID, byPerson.Acting = wire.NewID(), ""
	gone := errors.New("the change fails")
	err := database.Write(ctx, func(tx pgx.Tx) error {
		return errors.Join(made.Changed(ctx, tx, about), gone)
	})
	if !errors.Is(err, gone) {
		t.Fatal(err)
	}
	err = database.Write(ctx, func(tx pgx.Tx) error {
		return errors.Join(
			made.Refused(ctx, tx, byPerson), made.Refused(ctx, tx, byAgent), made.Changed(ctx, tx, about))
	})
	if err != nil {
		t.Fatal(err)
	}

	var rejected struct {
		Declaration wire.ID          `json:"declaration"`
		Stage       string           `json:"stage"`
		Evidence    wire.EvidenceRef `json:"evidence"`
	}
	event := told.next(t)
	if err := event.Decode(&rejected); err != nil || event.Type != "k11.content.rejected" {
		t.Fatalf("%s: %v", event.Type, err)
	}
	if rejected.Declaration != byAgent.ID || rejected.Stage != "decision" || rejected.Evidence.Sequence != 7 {
		t.Errorf("%+v", rejected)
	}
	var changed struct {
		Referral wire.ID        `json:"referral"`
		State    referral.State `json:"state"`
		Expires  wire.Timestamp `json:"expires"`
	}
	event = told.next(t)
	if err := event.Decode(&changed); err != nil || event.Type != "k11.referral.changed" {
		t.Fatalf("%s: %v", event.Type, err)
	}
	if changed.Referral != about.ID || changed.State != referral.Pending || !changed.Expires.Equal(noon) {
		t.Errorf("%+v", changed)
	}
}

func TestAnEventOutsideTheContractUndoesTheChange(t *testing.T) {
	made, database, _ := start(t)
	forgotten := waiting()
	forgotten.State = "forgotten"
	err := database.Write(t.Context(), func(tx pgx.Tx) error {
		return made.Changed(t.Context(), tx, forgotten)
	})
	if err == nil {
		t.Error("an event with an unknown state waits")
	}
}
