package postgres_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// Settled implements postgres.Journal.
func (s *stage) Settled(_ context.Context, _ pgx.Tx, settled execution.Execution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settled = append(s.settled, settled)
	return s.broken
}

// Prove implements postgres.Journal. The entries about every outcome so far have the numbers 11 and 12.
func (s *stage) Prove(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.broken != nil {
		return s.broken
	}
	return s.database.Write(ctx, func(tx pgx.Tx) error {
		for _, each := range s.settled {
			err := errors.Join(postgres.Notes{}.Outcome(ctx, tx, each.ID, entry(11)),
				postgres.Notes{}.End(ctx, tx, each.Declared.Attempt, entry(12)))
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// permit declares a mail and allows it.
func (s *stage) permit(key string) declaration.Declaration {
	s.t.Helper()
	declared := s.allowed(s.begin(s.wish(wire.NewID(), key)))
	s.end(declared, nil)
	return s.find(declared.ID)
}

// sending returns the execution of a declaration as the executor begins it.
func (s *stage) sending(declared declaration.Declaration, key string) execution.Execution {
	return execution.Execution{
		ID: wire.NewID(), Declared: declared, Caller: "k06-proxy", Key: key, Content: wire.SHA256([]byte(key)),
		State: execution.Sending, Guarantee: installation.Unverifiable, Started: s.now(),
		Until: s.now().Add(2 * time.Minute), Guardian: guardian,
		Rulebook: "0123456789abcdef", Sent: wire.SHA256([]byte("content")),
		Receipt: execution.Receipt{
			Signed: jose.SignatureSet{
				Payload: "e30", Signatures: []jose.SetSignature{{Protected: "e30", Signature: "b25l"}},
			},
			Hash: wire.SHA256([]byte("receipt")),
		},
		Parameters: []byte(toBen),
	}
}

// send permits a mail and begins its execution.
func (s *stage) send(key string) execution.Execution {
	s.t.Helper()
	begun := s.sending(s.permit(key), key)
	if err := s.executions[0].Begin(s.t.Context(), begun); err != nil {
		s.t.Fatal(err)
	}
	return begun
}

// ended returns an execution with its outcome.
func (s *stage) ended(begun execution.Execution, state execution.State, reason string) execution.Execution {
	begun.State, begun.Reason, begun.Ended = state, reason, s.now()
	return begun
}

// known returns an execution as the second instance finds it by its request.
func (s *stage) known(key string) execution.Execution {
	s.t.Helper()
	found, known, err := s.executions[1].Known(s.t.Context(), "k06-proxy", key)
	if err != nil || !known {
		s.t.Fatalf("%s: %t, %v", key, known, err)
	}
	return found
}

// alike compares an execution that was stored with what was found. The parameters do not come back.
func alike(t *testing.T, got, stored execution.Execution) {
	t.Helper()
	if got.Declared.ID != stored.Declared.ID || got.Declared.Execution != stored.ID ||
		got.Declared.State != declaration.Executed {
		t.Errorf("the declaration is %+v", got.Declared)
	}
	stored.Parameters = nil
	var texts [2]string
	for index, each := range []execution.Execution{got, stored} {
		each.Declared = declaration.Declaration{}
		for _, at := range []*time.Time{&each.Started, &each.Until, &each.Ended} {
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

func TestAnActionBeginsOnce(t *testing.T) {
	made := open(t)
	declared := made.permit("one")
	var begun atomic.Pointer[execution.Execution]
	together(8, func(index int) {
		sent := made.sending(declared, fmt.Sprint("request ", index))
		err := made.executions[index%2].Begin(t.Context(), sent)
		switch {
		case err == nil && !begun.CompareAndSwap(nil, &sent):
			t.Error("a second one has begun")
		case err != nil && !errors.Is(err, declaration.ErrState):
			t.Error(err)
		}
	})
	if begun.Load() == nil {
		t.Fatal("nobody has begun")
	}
	alike(t, made.known(begun.Load().Key), *begun.Load())
	if count := made.count("SELECT count(*) FROM execution"); count != 1 {
		t.Errorf("%d executions", count)
	}
	// The attempt waits for the outcome, however long that takes.
	made.wait(time.Hour)
	made.expire()
	if len(made.over) != 0 {
		t.Errorf("ended without an outcome: %+v", made.over)
	}
}

func TestOnlyWhatIsAllowedBegins(t *testing.T) {
	made := open(t)
	left, forbidden, late := made.permit("withdrawn"), made.permit("forbidden"), made.permit("late")
	made.withdraw(left.ID)
	if err := made.executions[0].Recant(t.Context(), recanted(forbidden)); err != nil {
		t.Fatal(err)
	}
	made.wait(4 * time.Minute)
	made.expire()
	for _, declared := range []declaration.Declaration{left, forbidden, late} {
		err := made.executions[0].Begin(t.Context(), made.sending(declared, declared.Key))
		if !errors.Is(err, declaration.ErrState) {
			t.Errorf("%s: %v", declared.Key, err)
		}
	}
	if count := made.count("SELECT count(*) FROM execution"); count != 0 {
		t.Errorf("%d executions", count)
	}
}

func TestAKeyBelongsToOneExecution(t *testing.T) {
	made := open(t)
	made.send("one")
	other := made.permit("other")
	err := made.executions[1].Begin(t.Context(), made.sending(other, "one"))
	if !errors.Is(err, declaration.ErrOtherRequest) {
		t.Errorf("%v", err)
	}
	if state := made.find(other.ID).State; state != declaration.Allowed {
		t.Errorf("the other action is %s", state)
	}
	if _, known, err := made.executions[0].Known(t.Context(), "k07", "one"); known || err != nil {
		t.Errorf("somebody else's key: %t, %v", known, err)
	}
}
