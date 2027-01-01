package journal_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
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

// chain stands in for K13. It takes nothing as long as it is down.
type chain struct {
	mu       sync.Mutex
	down     bool
	keys     []string
	entries  []string
	versions []int
}

func (c *chain) Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keys = append(c.keys, entry.Key)
	if c.down {
		return wire.EvidenceRef{}, errors.New("k13 does not answer")
	}
	call, _ := callctx.From(ctx)
	fields, _ := entry.Fields.(jsontext.Value)
	c.entries = append(c.entries, fmt.Sprintf("%s %s %s %s", call.Purpose, call.Run, entry.Type, fields))
	c.versions = append(c.versions, entry.Version)
	return wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256(fields)}, nil
}

// set says whether K13 is down from now on.
func (c *chain) set(down bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.down = down
}

// tried returns the keys of all tries so far, and the entries that were taken.
func (c *chain) tried() (keys, entries []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.keys), slices.Clone(c.entries)
}

// notes keeps what is proven: attempts that have ended, executions with an outcome, and rules in force.
type notes struct {
	ended   chan declaration.Attempt
	settled chan wire.ID
	enacted chan string
}

// End implements journal.Notes.
func (n notes) End(_ context.Context, _ pgx.Tx, at declaration.Attempt, entry wire.EvidenceRef) error {
	n.ended <- at
	return isPlace(entry)
}

// Outcome implements journal.Notes.
func (n notes) Outcome(_ context.Context, _ pgx.Tx, id wire.ID, entry wire.EvidenceRef) error {
	n.settled <- id
	return isPlace(entry)
}

// isPlace returns an error for an entry that is none of the chain of these tests.
func isPlace(entry wire.EvidenceRef) error {
	if entry.Sequence != 7 {
		return errors.New("not the place of the entry")
	}
	return nil
}

// stage is a journal that sends what it gets, with those who receive it.
type stage struct {
	*journal.Journal
	*bus

	database *store.Store
	chain    *chain
	limits   *limits
	notes    notes
}

// start returns the stage with an empty database.
func start(t *testing.T) *stage {
	t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	installation := servicetest.New(t)
	made := &stage{
		bus: &bus{make(chan events.Event, 10)}, chain: &chain{}, limits: &limits{},
		notes: notes{make(chan declaration.Attempt, 10), make(chan wire.ID, 10), make(chan string, 10)},
	}
	_, err = unittest.Run(t, installation, "k11", storetest.Settings(t, installation),
		func(ctx context.Context, base *unit.Base) (err error) {
			if made.database, err = store.Open(ctx, base, steps, ""); err != nil {
				return err
			}
			made.Journal = journal.New(made.database, journal.Others{
				Bus: made.bus, Chain: made.chain, Limits: made.limits, Notes: made.notes,
			}, base.Log)
			made.Attach(base)
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	return made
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
	made := start(t)
	ctx, about := t.Context(), waiting()
	byAgent := declaration.Declaration{ID: wire.NewID(), Acting: "a-01h2xcejqtf2nbrexx3vqjhp51", Action: "mail.send"}
	byAgent.Decision.Rules = []string{"baseline.text.account-number@1"}
	byAgent.Decision.Evidence = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256(nil)}
	byPerson := byAgent
	byPerson.ID, byPerson.Acting = wire.NewID(), ""
	gone := errors.New("the change fails")
	err := made.database.Write(ctx, func(tx pgx.Tx) error {
		return errors.Join(made.Changed(ctx, tx, about), gone)
	})
	if !errors.Is(err, gone) {
		t.Fatal(err)
	}
	err = made.database.Write(ctx, func(tx pgx.Tx) error {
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
	event := made.next(t)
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
	event = made.next(t)
	if err := event.Decode(&changed); err != nil || event.Type != "k11.referral.changed" {
		t.Fatalf("%s: %v", event.Type, err)
	}
	if changed.Referral != about.ID || changed.State != referral.Pending || !changed.Expires.Equal(noon) {
		t.Errorf("%+v", changed)
	}
}

func TestAnEventOutsideTheContractUndoesTheChange(t *testing.T) {
	made := start(t)
	forgotten := waiting()
	forgotten.State = "forgotten"
	for name, tell := range map[string]func(context.Context, pgx.Tx, referral.Referral) error{
		"event": made.Changed, "entry": made.Undecided,
	} {
		err := made.database.Write(t.Context(), func(tx pgx.Tx) error {
			return tell(t.Context(), tx, forgotten)
		})
		if err == nil {
			t.Errorf("an %s with an unknown state waits", name)
		}
	}
}

func TestWhatEndsWithoutACallIsProvenInItsRun(t *testing.T) {
	made := start(t)
	ctx, about := t.Context(), waiting()
	about.Bound.Purpose, about.State = "finance.payments", referral.Expired
	last := declaration.Declaration{
		Purpose: "office.mail", Run: wire.NewID(), StepToken: wire.NewID(),
		Attempt: declaration.Attempt{Plan: wire.NewID(), Step: 3, Number: 1},
	}
	made.chain.set(true)
	err := made.database.Write(ctx, func(tx pgx.Tx) error {
		return errors.Join(
			made.Ended(ctx, tx, last, declaration.End{Result: declaration.Failed, Reason: declaration.TokenExpired}),
			made.Undecided(ctx, tx, about))
	})
	if err != nil {
		t.Fatal(err)
	}
	for keys, _ := made.chain.tried(); len(keys) < 2; keys, _ = made.chain.tried() {
		time.Sleep(20 * time.Millisecond)
	}
	// The unit is updated meanwhile, and the types have other versions afterwards.
	err = made.database.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, trusttest.Aged)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	made.chain.set(false)
	select {
	case at := <-made.notes.ended:
		if at != last.Attempt {
			t.Errorf("the end of %+v is proven", at)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("nothing is proven")
	}

	var keys, entries []string
	for end := time.Now().Add(10 * time.Second); len(entries) < 2 && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
		keys, entries = made.chain.tried()
	}
	wanted := []string{
		fmt.Sprintf(`office.mail %s t.step {"attempt":1,"jti":%q,"plan":%q,`+
			`"reason":"token_expired","result":"failed","step":3}`, last.Run, last.StepToken, last.Attempt.Plan),
		fmt.Sprintf(`finance.payments %s h.approval {"declaration":%q,"referral":%q,"result":"expired"}`,
			about.Run, about.Declaration, about.ID),
	}
	if !slices.Equal(entries, wanted) {
		t.Errorf("%q\ninstead of\n%q", entries, wanted)
	}
	made.chain.mu.Lock()
	defer made.chain.mu.Unlock()
	if !slices.Equal(made.chain.versions, []int{1, 1}) {
		t.Errorf("sent with the versions %v", made.chain.versions)
	}
	// Every try of an entry has the same key, so K13 knows a repeat.
	if keys = slices.Compact(keys); len(keys) != 2 {
		t.Errorf("%d keys for two entries", len(keys))
	}
}
