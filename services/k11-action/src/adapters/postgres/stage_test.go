// The stage of these tests: the records over a real database, as two instances of the unit see them, and a
// clock that the test sets.

package postgres_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

const (
	anna    wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	clerk   wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp51"
	mailbox                = "smtp:mailbox/self"
	toBen                  = `{"body":"At noon?","subject":"Lunch","to":["ben@example.org"]}`
)

// run is the one that the declarations of these tests belong to.
var run = wire.NewID()

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is a database with everything around it.
type stage struct {
	t *testing.T
	// instances are two of the unit on the same database, and executions are theirs.
	instances  [2]*postgres.Records
	executions [2]*postgres.Executions
	database   *store.Store

	mu    sync.Mutex
	clock time.Time
	// broken lets the journal fail.
	broken error
	// changed, refused, undecided, over, settled, resolved and adopted are what the journal has told.
	changed   []referral.Referral
	refused   []declaration.Declaration
	undecided []wire.ID
	over      []over
	settled   []execution.Execution
	resolved  []execution.Execution
	adopted   []rulebook.Document
	// sealed is what the box has encrypted, by its place.
	sealed map[string][]byte
}

// open returns the records in an empty database.
func open(t *testing.T) *stage {
	t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	installation := servicetest.New(t)
	made := &stage{t: t, clock: time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC), sealed: map[string][]byte{}}
	settings := storetest.Settings(t, installation)
	for index := range made.instances {
		if made.database, err = storetest.OpenWith(t, installation, settings, steps); err != nil {
			t.Fatal(err)
		}
		made.instances[index] = postgres.NewRecords(made.database, made, made)
		made.instances[index].Now = made.now
		made.executions[index] = postgres.NewExecutions(made.instances[index])
	}
	return made
}

// now returns the time of the stage.
func (s *stage) now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clock
}

// wait lets time pass.
func (s *stage) wait(span time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = s.clock.Add(span)
}

// breaks lets the journal fail from now on; nil ends that.
func (s *stage) breaks(reason error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broken = reason
}

// Seal implements postgres.Box. What it encrypts stays here, so nothing of it can be in the database.
func (s *stage) Seal(_ context.Context, value []byte, place string) (keys.Sealed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sealed[place] = slices.Clone(value)
	return keys.Sealed{Key: "k11.data/test@1", Wrapped: []byte("wrapped"), Data: []byte(place)}, nil
}

// Open implements postgres.Box.
func (s *stage) Open(_ context.Context, sealed keys.Sealed, place string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if string(sealed.Data) != place {
		return nil, errors.New("sealed for another place")
	}
	return s.sealed[place], nil
}

// Changed implements postgres.Journal.
func (s *stage) Changed(_ context.Context, _ pgx.Tx, about referral.Referral) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed = append(s.changed, about)
	return s.broken
}

// Refused implements postgres.Journal.
func (s *stage) Refused(_ context.Context, _ pgx.Tx, denied declaration.Declaration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refused = append(s.refused, denied)
	return s.broken
}

// wish returns a declaration of the first attempt of a plan step, as the desk makes it.
func (s *stage) wish(plan wire.ID, key string) declaration.Declaration {
	now := s.now()
	return declaration.Declaration{
		ID: wire.NewID(), Attempt: declaration.Attempt{Plan: plan, Step: 3, Number: 1},
		StepToken: "0194b0a0-0000-7000-8000-000000000001", StepEnds: now.Add(3 * time.Minute),
		Caller: "k06-proxy", Key: key, Content: wire.SHA256([]byte(key)), Round: 1, Until: now.Add(10 * time.Second),
		Created: now, Run: run, Area: "finance", Purpose: "office.mail", Principal: anna, Acting: clerk,
		Delegation: "0194b0a0-0000-7000-8000-000000000002", Action: "mail.send", Tool: "mail-gateway@1.4.0",
		Target: mailbox, Params: wire.SHA256([]byte(toBen)), State: declaration.Open,
	}
}

// begin lets the first instance begin a declaration.
func (s *stage) begin(wish declaration.Declaration) declaration.Declaration {
	s.t.Helper()
	begun, err := s.instances[0].Begin(s.t.Context(), wish)
	if err != nil || begun.State != declaration.Open {
		s.t.Fatalf("%s, %v", begun.State, err)
	}
	return begun
}

// end lets the second instance store a decision, with a referral when it is new.
func (s *stage) end(decided declaration.Declaration, opened *referral.Referral) {
	s.t.Helper()
	if err := s.instances[1].End(s.t.Context(), decided, opened); err != nil {
		s.t.Fatal(err)
	}
}

// allowed returns a declaration with its action token.
func (s *stage) allowed(begun declaration.Declaration) declaration.Declaration {
	begun.State = declaration.Allowed
	begun.Decision = declaration.Decision{
		Result: rulebook.Allow, Rules: []string{"default.text.recipient-outside@1"}, Rulebook: "0123456789abcdef",
		Facts: wire.SHA256([]byte("facts")), Evidence: entry(1),
	}
	begun.Reservation = wire.NewID()
	begun.Token = declaration.Token{ID: wire.NewID(), Text: "signed", Expires: s.now().Add(2 * time.Minute)}
	return begun
}

// denied returns a declaration that a step of the decision has denied.
func denied(begun declaration.Declaration, step declaration.Step) declaration.Declaration {
	begun.State = declaration.Denied
	begun.Decision = declaration.Decision{Result: rulebook.Deny, Step: step, Evidence: entry(1), StepEvidence: entry(2)}
	return begun
}

// referred returns a declaration that waits for a person, and the referral for it.
func (s *stage) referred(begun declaration.Declaration) (declaration.Declaration, *referral.Referral) {
	now := s.now()
	opened := &referral.Referral{
		ID: wire.NewID(), Declaration: begun.ID, Run: begun.Run, Bound: begun.Bound(),
		Rules: []string{"default.payment.second-person@1"}, Reasons: []string{"A second person confirms it"},
		Parameters: []byte(toBen), Facts: []byte(`{"recipients":{"count":1}}`), Validity: referral.Standard,
		State: referral.Pending, Created: now, Expires: now.Add(referral.Patience),
	}
	return joined(begun, opened.ID), opened
}

// joined returns a declaration that waits for a person who has been asked already.
func joined(begun declaration.Declaration, id wire.ID) declaration.Declaration {
	begun.State = declaration.Referred
	begun.Decision = declaration.Decision{
		Result: rulebook.Refer, Step: declaration.StepRules, Rules: []string{"default.payment.second-person@1"},
		Referral: id, Evidence: entry(1),
	}
	return begun
}

// entry returns a place in the evidence chain.
func entry(number uint64) wire.EvidenceRef {
	return wire.EvidenceRef{Sequence: number, Hash: wire.SHA256([]byte(fmt.Sprint(number)))}
}

// execute changes the database beside the records.
func (s *stage) execute(statement string, arguments ...any) {
	s.t.Helper()
	err := s.database.Write(s.t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(s.t.Context(), statement, arguments...)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

// count returns a number from the database.
func (s *stage) count(statement string, arguments ...any) (found int) {
	s.t.Helper()
	err := s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), statement, arguments...).Scan(&found)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

// together runs work many times at once.
func together(times int, work func(index int)) {
	var group sync.WaitGroup
	for index := range times {
		group.Go(func() { work(index) })
	}
	group.Wait()
}

// same compares two declarations. Times come back in the zone of the machine.
func same(t *testing.T, got, wanted declaration.Declaration) {
	t.Helper()
	var texts [2]string
	for index, each := range []declaration.Declaration{got, wanted} {
		for _, at := range []*time.Time{&each.StepEnds, &each.Until, &each.Created, &each.Token.Expires} {
			*at = at.UTC()
		}
		text, err := json.Marshal(each)
		if err != nil {
			t.Fatal(err)
		}
		texts[index] = string(text)
	}
	if texts[0] != texts[1] {
		t.Errorf("%s\ninstead of\n%s", texts[0], texts[1])
	}
}
