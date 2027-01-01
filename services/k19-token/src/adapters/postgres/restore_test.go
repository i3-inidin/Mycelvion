// What happens when an older copy of the ledger comes back.

package postgres_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/epochs"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

// past is a ledger with a history of which there are copies.
type past struct {
	*stage

	random *rand.Rand
	plans  []wire.ID
	// gone are the tokens that have left K19.
	gone []ledger.Token
	// copies are the ledger at the beginning and after every step.
	copies []string
}

// Whatever happened after a copy of the ledger was made: when it comes back, the evidence chain shows what
// is missing, no token can be used that is over, and no attempt that was used gets another token.
func TestNothingFromBeforeARestoreWorks(t *testing.T) {
	const seeds = 4
	begun, current := 0, 0
	for seed := range uint64(seeds) {
		made := &past{
			stage: open(t), plans: []wire.ID{wire.NewID()},
			random: rand.New(rand.NewPCG(seed, 2)), //nolint:gosec // a test that can be repeated, no secret
		}
		made.copies = append(made.copies, made.save())
		if needed, err := made.keeper().Check(t.Context()); err != nil || !needed {
			t.Fatalf("the first epoch: %v, %v", needed, err)
		}
		for range 40 {
			made.copies = append(made.copies, made.save())
			made.happen()
		}
		made.copies = append(made.copies, made.save())
		complete, last := made.chain, made.states()
		for step, each := range made.copies {
			made.chain = complete
			if made.comesBack(fmt.Sprintf("seed %d, copy %d", seed, step), each, last) {
				begun++
			} else if step == len(made.copies)-1 {
				current++
			}
		}
	}
	if begun < 40 || current != seeds {
		t.Errorf("%d copies needed a new epoch, and %d of %d current ones none", begun, current, seeds)
	}
}

// Ledger and evidence chain can come back from the same backup. Then they fit together, and only the new epoch of the
// chain shows that something is lost.
func TestALedgerThatComesBackWithTheChainBeginsAnEpoch(t *testing.T) {
	made := open(t)
	if _, err := made.keeper().Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	used, left := made.issued(wire.NewID(), 1, "a"), made.issued(wire.NewID(), 1, "b")
	made.seal(used)
	made.seal(left)
	copied, proven := made.save(), made.chain
	if !made.use(used.Claims.ID) {
		t.Fatal("the token cannot be used")
	}
	// The chain can have lost entries more than once since the backup.
	for _, epoch := range []uint64{2, 5} {
		made.restore(copied)
		made.chain = proven
		made.chain.Chain = epoch
		if begun, err := made.keeper().Check(t.Context()); err != nil || !begun {
			t.Errorf("epoch %d of the chain: %v, %v", epoch, begun, err)
		}
		if made.use(used.Claims.ID) || made.use(left.Claims.ID) {
			t.Errorf("epoch %d of the chain: a token from before counts", epoch)
		}
		if again, err := made.keeper().Check(t.Context()); err != nil || again {
			t.Errorf("epoch %d of the chain: another start needs another epoch: %v, %v", epoch, again, err)
		}
	}
}

// keeper returns the keeper of an instance that has just started.
func (s *stage) keeper() *epochs.Keeper { return epochs.NewKeeper(s.instances[0], s, s.now) }

// happen lets one thing happen.
func (p *past) happen() {
	switch p.random.IntN(8) {
	case 0, 1, 2, 3:
		p.ask()
	case 4, 5:
		if len(p.gone) > 0 {
			p.use(p.gone[p.random.IntN(len(p.gone))].Claims.ID)
		}
	case 6:
		p.revoke(halt(revocations.Plan, string(p.plans[p.random.IntN(len(p.plans))])))
	default:
		p.wait(time.Duration(p.random.IntN(20)) * time.Second)
	}
}

// ask lets a request for a token come as far as it does.
func (p *past) ask() {
	p.t.Helper()
	if p.random.IntN(3) == 0 {
		p.plans = append(p.plans, wire.NewID())
	}
	plan := p.plans[p.random.IntN(len(p.plans))]
	made, err := p.instances[0].Reserve(p.t.Context(), p.wish(plan, 1+p.random.IntN(2), string(wire.NewID())))
	if errors.Is(err, ledger.ErrStepTaken) || errors.Is(err, ledger.ErrUnresolved) {
		return
	}
	if err != nil {
		p.t.Fatal(err)
	}
	reached := p.random.IntN(5)
	if reached > 0 {
		p.seal(made)
	}
	if reached > 1 {
		gone, err := p.instances[0].Leave(p.t.Context(), made.Claims.ID, signingKey)
		if err != nil {
			p.t.Fatal(err)
		}
		p.gone = append(p.gone, gone)
	}
}

// seal proves that a token was issued.
func (s *stage) seal(token ledger.Token) {
	step := token.Claims.Step
	s.prove(epochs.Proven{Epoch: token.Claims.Epoch, Issued: []epochs.Issued{{
		ID: token.Claims.ID, Plan: step.Plan, Step: step.Number, Attempt: step.Attempt,
		Epoch: token.Claims.Epoch, Expires: wire.At(token.Claims.End()),
	}}})
}

// use uses a token and reports whether that is possible.
func (s *stage) use(id wire.ID) bool {
	s.t.Helper()
	_, err := s.instances[1].Use(s.t.Context(), id, payment)
	if err != nil && !errors.Is(err, ledger.ErrOver) {
		s.t.Fatal(err)
	}
	return err == nil
}

// states returns the tokens that have left K19, as the ledger has them now. Those it does not know are
// missing.
func (p *past) states() map[wire.ID]ledger.Token {
	p.t.Helper()
	found := map[wire.ID]ledger.Token{}
	for _, each := range p.gone {
		token, err := p.instances[0].Find(p.t.Context(), each.Claims.ID)
		if err == nil {
			found[each.Claims.ID] = token
		} else if !errors.Is(err, ledger.ErrUnknown) {
			p.t.Fatal(err)
		}
	}
	return found
}

// comesBack puts a copy in the place of the ledger, whose last state it gets. It reports whether that
// needed a new epoch.
func (p *past) comesBack(name, copied string, last map[wire.ID]ledger.Token) bool {
	p.t.Helper()
	p.restore(copied)
	before, proven := p.states(), p.chain
	begun, err := p.keeper().Check(p.t.Context())
	if err != nil {
		p.t.Fatalf("%s: %v", name, err)
	}
	for _, each := range p.gone {
		id := each.Claims.ID
		if p.use(id) && (begun || !last[id].Open(p.now())) {
			p.t.Errorf("%s: a token that is over was used", name)
		}
		// A token that had not left when the copy was made, and that nobody used, may make room.
		known, found := before[id]
		if taken := !found || known.Left || last[id].State == ledger.Consumed; taken {
			p.staysTaken(name, each.Claims.Step)
		}
	}
	at, err := p.instances[1].Position(p.t.Context())
	if err != nil || begun && (at.Epoch <= proven.Epoch || at.Number <= proven.Revision) {
		p.t.Errorf("%s: the ledger goes on at %+v after epoch %d and revision %d, %v",
			name, at, proven.Epoch, proven.Revision, err)
	}
	p.goesOn(name)
	return begun
}

// staysTaken checks that an attempt gets no other token.
func (p *past) staysTaken(name string, step callctx.Step) {
	p.t.Helper()
	wish := p.wish(step.Plan, step.Attempt, string(wire.NewID()))
	if _, err := p.instances[1].Reserve(p.t.Context(), wish); !errors.Is(err, ledger.ErrStepTaken) {
		p.t.Errorf("%s: attempt %d gets another token: %v", name, step.Attempt, err)
	}
}

// goesOn checks that new tokens work, and that nothing is missing any more.
func (p *past) goesOn(name string) {
	p.t.Helper()
	fresh := p.issued(wire.NewID(), 1, string(wire.NewID()))
	p.seal(fresh)
	if !p.use(fresh.Claims.ID) {
		p.t.Errorf("%s: a new token cannot be used", name)
	}
	if again, err := p.keeper().Check(p.t.Context()); err != nil || again {
		p.t.Errorf("%s: another start needs another epoch: %v, %v", name, again, err)
	}
}

// save returns a copy of the ledger.
func (s *stage) save() (copied string) {
	s.t.Helper()
	err := s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), `SELECT json_build_object(
  'ledger', (SELECT json_agg(l) FROM ledger AS l),
  'token', (SELECT coalesce(json_agg(t), '[]') FROM token AS t),
  'revocation', (SELECT coalesce(json_agg(r), '[]') FROM revocation AS r))::text`).Scan(&copied)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return copied
}

// restore puts a copy in the place of the ledger.
func (s *stage) restore(copied string) {
	s.t.Helper()
	s.execute("TRUNCATE ledger, token, revocation")
	for _, statement := range []string{
		"INSERT INTO ledger SELECT * FROM json_populate_recordset(NULL::ledger, $1::json -> 'ledger')",
		"INSERT INTO token SELECT * FROM json_populate_recordset(NULL::token, $1::json -> 'token')",
		"INSERT INTO revocation SELECT * FROM json_populate_recordset(NULL::revocation, $1::json -> 'revocation')",
	} {
		s.execute(statement, copied)
	}
}
