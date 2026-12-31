package consuming_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/consuming"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

var (
	payment = wire.SHA256([]byte("payment"))
	// tool is what the token of every test can be stopped by.
	tool = revocations.Reach{Scope: revocations.Tool, Target: "erp-payments"}
)

// world plays everybody whom a use needs, and notes who was asked in which order.
type world struct {
	t     *testing.T
	steps []string
	// fails has the error of a step.
	fails  map[string]error
	halted *problem.Problem
	proven []evidence.Entry
}

// step notes a step and returns its error.
func (w *world) step(name string) error {
	w.steps = append(w.steps, name)
	return w.fails[name]
}

// Find implements consuming.Ledger.
func (w *world) Find(context.Context, wire.ID) (ledger.Token, error) {
	return ledger.Token{Reaches: []revocations.Reach{tool}}, w.step("find")
}

// CheckUse implements consuming.Halts.
func (w *world) CheckUse(_ callctx.Call, uses ...halt.Use) *problem.Problem {
	if !slices.Equal(uses, []halt.Use{{Scope: halt.Tool, Target: "erp-payments"}}) {
		w.t.Errorf("halts are checked for %v", uses)
	}
	_ = w.step("halts")
	return w.halted
}

// Use implements consuming.Ledger.
func (w *world) Use(_ context.Context, _ wire.ID, parameters wire.Hash) (ledger.Token, error) {
	if parameters != payment {
		w.t.Errorf("used for %s", parameters)
	}
	return ledger.Token{State: ledger.Consumed}, w.step("use")
}

// Settle implements consuming.Journal.
func (w *world) Settle(context.Context) error { return w.step("settle") }

// Write implements consuming.Proofs.
func (w *world) Write(_ context.Context, entry evidence.Entry) (wire.EvidenceRef, error) {
	w.proven = append(w.proven, entry)
	return wire.EvidenceRef{Sequence: 7}, w.step("proof")
}

// consume uses a token in this world.
func (w *world) consume(id wire.ID) (ledger.Token, error) {
	consumer := &consuming.Consumer{Halts: w, Ledger: w, Journal: w, Proofs: w}
	return consumer.Consume(w.t.Context(), callctx.NewCall("operations"), id, payment)
}

func TestAUseCountsOnceItIsProven(t *testing.T) {
	made := &world{t: t}
	if used, err := made.consume(wire.NewID()); err != nil || used.State != ledger.Consumed {
		t.Errorf("%+v, %v", used, err)
	}
	if order := []string{"find", "halts", "use", "settle"}; !slices.Equal(made.steps, order) {
		t.Errorf("asked %q instead of %q", made.steps, order)
	}
	missing := errors.New("no answer from K13")
	made = &world{t: t, fails: map[string]error{"settle": missing}}
	if used, err := made.consume(wire.NewID()); !errors.Is(err, missing) || used.State == ledger.Consumed {
		t.Errorf("a use without its proof: %+v, %v", used, err)
	}
}

func TestAHaltComesBeforeTheUse(t *testing.T) {
	made := &world{t: t, halted: servicetest.Catalogue(t, "k19").New("halted.halt")}
	_, err := made.consume(wire.NewID())
	if failure, found := problem.As(err); !found || !failure.HasReason("halted.halt") {
		t.Errorf("%v", err)
	}
	if order := []string{"find", "halts"}; !slices.Equal(made.steps, order) {
		t.Errorf("asked %q instead of %q", made.steps, order)
	}
}

func TestEveryRefusalIsProven(t *testing.T) {
	for name, each := range map[string]struct {
		step   string
		cause  error
		result string
	}{
		"unknown":                     {"find", ledger.ErrUnknown, "invalid"},
		"used up or revoked":          {"use", ledger.ErrOver, "invalid"},
		"expired":                     {"use", errors.Join(ledger.ErrOver, ledger.ErrExpired), "expired"},
		"issued for other parameters": {"use", ledger.ErrMismatch, "mismatch"},
	} {
		made, id := &world{t: t, fails: map[string]error{each.step: each.cause}}, wire.NewID()
		_, err := made.consume(id)
		refused, known := errors.AsType[*consuming.RefusedError](err)
		if !known || !errors.Is(err, each.cause) || refused.Evidence.Sequence != 7 || len(made.proven) != 1 {
			t.Errorf("%s: %v with %d entries", name, err, len(made.proven))
			continue
		}
		fields, err := json.Marshal(made.proven[0].Fields)
		if err != nil {
			t.Fatal(err)
		}
		kind, _ := evidence.Types.EvidenceType(made.proven[0].Type)
		if err := kind.CheckFields(fields); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if text := string(fields); !strings.Contains(text, each.result) || !strings.Contains(text, string(id)) {
			t.Errorf("%s: the entry says %s", name, text)
		}
	}
}

func TestWithoutK13NothingIsRefusedEither(t *testing.T) {
	missing, broken := errors.New("no answer from K13"), errors.New("no database")
	made := &world{t: t, fails: map[string]error{"use": ledger.ErrOver, "proof": missing}}
	if _, err := made.consume(wire.NewID()); !errors.Is(err, missing) || errors.Is(err, ledger.ErrOver) {
		t.Errorf("a refusal without its proof: %v", err)
	}
	made = &world{t: t, fails: map[string]error{"use": broken}}
	if _, err := made.consume(wire.NewID()); !errors.Is(err, broken) || len(made.proven) > 0 {
		t.Errorf("without the database: %v with %d entries", err, len(made.proven))
	}
}
