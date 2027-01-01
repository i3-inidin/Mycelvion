package epochs_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/epochs"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

// noon is the time of every test.
var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

func TestALossIsWhatOnlyTheChainKnows(t *testing.T) {
	first, second := epochs.Issued{ID: wire.NewID(), Epoch: 7}, epochs.Issued{ID: wire.NewID(), Epoch: 7}
	proven := epochs.Proven{
		Issued: []epochs.Issued{first, second}, Consumed: []wire.ID{second.ID}, Epoch: 7, Revision: 4, Chain: 3,
	}
	// In the last two cases the ledger fits all that is left, as after a restore of both from the same backup.
	complete := map[wire.ID]ledger.State{first.ID: ledger.Reserved, second.ID: ledger.Consumed}
	for name, each := range map[string]struct {
		at     ledger.Position
		known  map[wire.ID]ledger.State
		needed bool
		// issued and used are how many tokens are lost, and how many uses.
		issued, used int
	}{
		"the ledger knows all of it": {ledger.Position{Epoch: 7, Number: 4, Chain: 3}, complete, false, 0, 0},
		"the ledger is ahead":        {ledger.Position{Epoch: 8, Number: 9, Chain: 3}, complete, false, 0, 0},
		"a token is lost": {
			ledger.Position{Epoch: 7, Number: 4, Chain: 3},
			map[wire.ID]ledger.State{second.ID: ledger.Consumed}, true, 1, 0,
		},
		"a use is lost": {
			ledger.Position{Epoch: 7, Number: 4, Chain: 3},
			map[wire.ID]ledger.State{first.ID: ledger.Invalid, second.ID: ledger.Reserved}, true, 0, 1,
		},
		"a revocation is lost":     {ledger.Position{Epoch: 7, Number: 3, Chain: 3}, complete, true, 0, 0},
		"an epoch is lost":         {ledger.Position{Epoch: 6, Number: 4, Chain: 3}, complete, true, 0, 0},
		"the ledger has no epoch":  {ledger.Position{Number: 4, Chain: 3}, complete, true, 0, 0},
		"the ledger has no tokens": {ledger.Position{}, nil, true, 2, 1},
		"the chain lost entries":   {ledger.Position{Epoch: 7, Number: 4, Chain: 2}, complete, true, 0, 0},
		"the chain is older":       {ledger.Position{Epoch: 7, Number: 4, Chain: 4}, complete, true, 0, 0},
	} {
		lost := proven.Beyond(each.at, each.known)
		if lost.Needed != each.needed || len(lost.Issued) != each.issued || len(lost.Used) != each.used {
			t.Errorf("%s: %+v", name, lost)
		}
		if lost.Compared != each.at.Epoch || lost.Epoch != 7 || lost.Revision != 4 || lost.Chain != 3 {
			t.Errorf("%s: compared with epoch %d, proven %d and %d", name, lost.Compared, lost.Epoch, lost.Revision)
		}
	}
	if lost := (epochs.Proven{}).Beyond(ledger.Position{}, nil); !lost.Needed {
		t.Error("a new ledger needs its first epoch")
	}
}

func TestALostAttemptStaysTaken(t *testing.T) {
	plan := wire.NewID()
	token := func(step int) epochs.Issued {
		return epochs.Issued{ID: wire.NewID(), Plan: plan, Step: step, Attempt: 1}
	}
	lost := epochs.Loss{Issued: []epochs.Issued{token(1), token(1), token(2), token(2), token(3)}}
	lost.Used = []wire.ID{lost.Issued[2].ID}
	// Of the first step the last token counts, and of the second the one that was used.
	left := []bool{false, true, true, false, true}
	for index, each := range lost.Tokens() {
		state, reason := ledger.Invalid, revocations.Restore
		if index == 2 {
			state, reason = ledger.Consumed, ""
		}
		if each.Left != left[index] || each.State != state || each.Reason != reason {
			t.Errorf("token %d of step %d: %+v", index, each.Step, each)
		}
	}
}

// platform plays the ledger and the chain.
type platform struct {
	at     ledger.Position
	proven epochs.Proven
	broken error
	// first lets something happen before an epoch begins.
	first func()
	begun []wire.ID
}

// Proven implements epochs.Chain.
func (p *platform) Proven(_ context.Context, since time.Time) (epochs.Proven, error) {
	if !since.Equal(noon.Add(-70 * time.Minute)) {
		return epochs.Proven{}, errors.New("wrong start " + since.String())
	}
	return p.proven, p.broken
}

// Position implements epochs.Ledger.
func (p *platform) Position(context.Context) (ledger.Position, error) { return p.at, nil }

// States implements epochs.Ledger.
func (p *platform) States(context.Context, []wire.ID) (map[wire.ID]ledger.State, error) {
	return map[wire.ID]ledger.State{}, nil
}

// Begin implements epochs.Ledger.
func (p *platform) Begin(_ context.Context, lost epochs.Loss, event wire.ID) (bool, error) {
	if p.first != nil {
		p.first()
		p.first = nil
	}
	if lost.Compared != p.at.Epoch {
		return false, nil
	}
	p.at.Epoch++
	p.begun = append(p.begun, event)
	return true, nil
}

func TestTheLedgerCountsOnceItIsCompared(t *testing.T) {
	made := &platform{broken: errors.New("no answer")}
	keeper := epochs.NewKeeper(made, made, func() time.Time { return noon })
	if err := keeper.Current(); !errors.Is(err, epochs.ErrNotCompared) {
		t.Errorf("before: %v", err)
	}
	if _, err := keeper.Check(t.Context()); !errors.Is(err, made.broken) || !errors.Is(keeper.Current(), made.broken) {
		t.Errorf("without an answer: %v, and then %v", err, keeper.Current())
	}
	made.broken = nil
	if begun, err := keeper.Check(t.Context()); err != nil || !begun || keeper.Current() != nil {
		t.Errorf("a new ledger: %v, %v, and then %v", begun, err, keeper.Current())
	}
	if begun, err := keeper.Check(t.Context()); err != nil || begun || len(made.begun) != 1 {
		t.Errorf("once more: %v, %v, %d epochs", begun, err, len(made.begun))
	}
}

func TestAnotherInstanceCanBeginTheEpoch(t *testing.T) {
	made := &platform{}
	made.first = func() { made.at.Epoch = 5 }
	keeper := epochs.NewKeeper(made, made, func() time.Time { return noon })
	if begun, err := keeper.Check(t.Context()); err != nil || begun || made.at.Epoch != 5 {
		t.Errorf("%v, %v, epoch %d", begun, err, made.at.Epoch)
	}
}

func TestARestoreBeginsAnEpochInAnyCase(t *testing.T) {
	made, event := &platform{at: ledger.Position{Epoch: 5}}, wire.NewID()
	keeper := epochs.NewKeeper(made, made, func() time.Time { return noon })
	if _, err := keeper.Check(t.Context()); err != nil || len(made.begun) > 0 {
		t.Fatalf("%d epochs, %v", len(made.begun), err)
	}
	made.first = func() {
		if err := keeper.Current(); !errors.Is(err, epochs.ErrRestored) {
			t.Errorf("while the epoch is not there: %v", err)
		}
	}
	if err := keeper.Restore(t.Context(), event); err != nil || keeper.Current() != nil {
		t.Errorf("%v, and then %v", err, keeper.Current())
	}
	if len(made.begun) != 1 || made.begun[0] != event {
		t.Errorf("epochs for %v", made.begun)
	}
	made.broken = errors.New("no answer")
	if err := keeper.Restore(t.Context(), event); !errors.Is(err, made.broken) || keeper.Current() == nil {
		t.Errorf("without an answer: %v, and then %v", err, keeper.Current())
	}
}
