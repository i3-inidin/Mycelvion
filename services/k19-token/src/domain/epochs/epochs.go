// Package epochs finds out whether the ledger has lost something, e.g. because an older copy of it was
// restored (K19 LLD 6). After a loss nobody knows which tokens were used or revoked, so a new epoch ends
// all of them, and every attempt that is proven keeps counting as taken.
package epochs

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

// Span is how far back the ledger is compared. A task plan lives for an hour at most, so nobody asks for
// an older attempt again.
const Span = 70 * time.Minute

var (
	// ErrNotCompared means that the ledger may lack something, so nobody can rely on it yet.
	ErrNotCompared = errors.New("the ledger is not compared with the evidence chain yet")
	// ErrRestored means that K18 has put back an older ledger.
	ErrRestored = errors.New("the ledger was restored, and its new epoch has not begun yet")
)

// Issued is a token as its entry in the evidence chain describes it.
type Issued struct {
	ID      wire.ID        `json:"jti"`
	Plan    wire.ID        `json:"plan"`
	Step    int            `json:"step"`
	Attempt int            `json:"attempt"`
	Epoch   int64          `json:"epoch"`
	Expires wire.Timestamp `json:"expires"`
}

// Proven is what the evidence chain says about tokens.
type Proven struct {
	// Issued are tokens that may have left K19, in their order, and Consumed those that were used.
	Issued   []Issued
	Consumed []wire.ID
	// Epoch and Revision are the highest ones that an entry names.
	Epoch, Revision int64
	// Chain is the epoch of the evidence chain itself. A new one means that the chain has lost entries.
	Chain uint64
}

// Loss is what is proven and the ledger does not know.
type Loss struct {
	// Needed says that the ledger needs a new epoch: after a loss, or because it has none yet.
	Needed bool
	// Compared is the epoch of the ledger that was compared.
	Compared int64
	// Epoch and Revision are the highest ones that are proven. Those of the ledger go on after them.
	Epoch, Revision int64
	// Chain is the epoch of the evidence chain that the ledger was compared with.
	Chain uint64
	// Issued are the tokens that the ledger does not have, and Used those of whose use it does not know.
	Issued []Issued
	Used   []wire.ID
}

// Lost is a token that only the evidence chain knows, as the ledger takes it in.
type Lost struct {
	Issued

	State  ledger.State       `json:"state"`
	Reason revocations.Reason `json:"reason"`
	// Left says that it counts as the token of its attempt that has left K19.
	Left bool `json:"has_left"`
}

// Ledger keeps the tokens; postgres.Ledger does.
type Ledger interface {
	Position(ctx context.Context) (ledger.Position, error)
	// States returns the states of those tokens that the ledger knows.
	States(ctx context.Context, ids []wire.ID) (map[wire.ID]ledger.State, error)
	// Begin starts a new epoch: it ends every token and takes in what was lost. If the event has started one
	// already, it does so only when another one is needed. It reports false when the ledger is not in the
	// epoch any more in which it was compared.
	Begin(ctx context.Context, lost Loss, event wire.ID) (bool, error)
}

// Chain is what K13 has about tokens; chain.Chain reads it.
type Chain interface {
	Proven(ctx context.Context, since time.Time) (Proven, error)
}

// Keeper knows whether the ledger can be relied on.
type Keeper struct {
	ledger Ledger
	chain  Chain
	now    func() time.Time

	// working lets one comparison wait for another.
	working sync.Mutex
	mu      sync.Mutex
	doubt   error
}

// NewKeeper returns the keeper of a ledger that was not compared yet.
func NewKeeper(kept Ledger, proven Chain, now func() time.Time) *Keeper {
	return &Keeper{ledger: kept, chain: proven, now: now, doubt: ErrNotCompared}
}

// Current returns nil when the ledger knows everything that is proven, and otherwise what is in the way.
func (k *Keeper) Current() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.doubt
}

// Check compares the ledger with the evidence chain, as at every start. It reports whether a new epoch had
// to begin.
func (k *Keeper) Check(ctx context.Context) (begun bool, err error) {
	return k.compare(ctx, "")
}

// Restore begins a new epoch because K18 has put back an older ledger. What was revoked since then may be
// proven nowhere, so the epoch begins even if nothing seems to be missing.
func (k *Keeper) Restore(ctx context.Context, event wire.ID) error {
	k.settle(ErrRestored)
	_, err := k.compare(ctx, event)
	return err
}

// compare looks for a loss, and begins a new epoch after one or for the event of a restore.
func (k *Keeper) compare(ctx context.Context, restored wire.ID) (begun bool, err error) {
	k.working.Lock()
	defer k.working.Unlock()
	defer func() { k.settle(err) }()
	for {
		missing, err := k.missing(ctx)
		if err != nil || !missing.Needed && restored == "" {
			return false, err
		}
		// Another instance can have begun an epoch meanwhile. Then the comparison says nothing any more.
		if begun, err := k.ledger.Begin(ctx, missing, restored); begun || err != nil {
			return begun, err
		}
	}
}

// missing returns what the ledger has lost.
func (k *Keeper) missing(ctx context.Context) (Loss, error) {
	proven, err := k.chain.Proven(ctx, k.now().Add(-Span))
	if err != nil {
		return Loss{}, err
	}
	// The ledger changes before anything is proven. It is read after the chain, so what other instances do
	// at the same time never looks like a loss.
	at, err := k.ledger.Position(ctx)
	if err != nil {
		return Loss{}, err
	}
	names := append([]wire.ID{}, proven.Consumed...)
	for _, each := range proven.Issued {
		names = append(names, each.ID)
	}
	known, err := k.ledger.States(ctx, names)
	if err != nil {
		return Loss{}, err
	}
	return proven.Beyond(at, known), nil
}

// settle notes whether the ledger can be relied on.
func (k *Keeper) settle(doubt error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.doubt = doubt
}

// Beyond returns what is proven beyond that which a ledger knows.
func (p Proven) Beyond(at ledger.Position, known map[wire.ID]ledger.State) Loss {
	missing := Loss{Compared: at.Epoch, Epoch: p.Epoch, Revision: p.Revision, Chain: p.Chain}
	for _, each := range p.Issued {
		if _, found := known[each.ID]; !found {
			missing.Issued = append(missing.Issued, each)
		}
	}
	for _, id := range p.Consumed {
		if state, found := known[id]; !found || state == ledger.Reserved {
			missing.Used = append(missing.Used, id)
		}
	}
	behind := at.Epoch == 0 || at.Epoch < p.Epoch || at.Number < p.Revision
	// What the chain has lost itself it cannot show, and the ledger can come from the same backup.
	lost := at.Chain != p.Chain
	missing.Needed = behind || lost || len(missing.Issued)+len(missing.Used) > 0
	return missing
}

// Tokens returns the lost tokens: used if that is proven, and otherwise over. One token of every attempt
// counts as the one that has left K19, so that the attempt stays taken.
func (l Loss) Tokens() []Lost {
	type attempt struct {
		plan         wire.ID
		step, number int
	}
	used := make(map[wire.ID]bool, len(l.Used))
	for _, id := range l.Used {
		used[id] = true
	}
	tokens, left := make([]Lost, len(l.Issued)), map[attempt]int{}
	for index, each := range l.Issued {
		tokens[index] = Lost{Issued: each, State: ledger.Invalid, Reason: revocations.Restore}
		if used[each.ID] {
			tokens[index].State, tokens[index].Reason = ledger.Consumed, ""
		}
		at := attempt{each.Plan, each.Step, each.Attempt}
		if before, found := left[at]; !found || tokens[before].State != ledger.Consumed {
			left[at] = index
		}
	}
	for _, index := range left {
		tokens[index].Left = true
	}
	return tokens
}
