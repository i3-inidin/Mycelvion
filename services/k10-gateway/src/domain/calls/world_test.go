// The world around the engine in its tests. It keeps a protocol, so that a test also sees in which order
// things happen.

package calls

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/health"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/masking"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/steps"
)

// answer lets a model end a call with an error.
type answer func(ctx context.Context) error

// world is everything around the engine.
type world struct {
	*Engine
	t *testing.T
	// answers has the models that fail; every other one answers.
	answers map[string]answer
	// says has what the models say to a question before the answer is complete.
	says map[string]func(ctx context.Context, take func(Part) error) error
	// question or texts is what the last model got.
	question Question
	texts    []string
	// step is the step that the calls carry out, and until the end of the token behind them; both can be
	// missing.
	step  *steps.Step
	until time.Time
	// budget is the largest amount that K16 grants.
	budget   float64
	broken   map[string]error
	protocol []string
	// writing happens while the chain writes the entry before a call.
	writing func()
	// begun has the entries before the calls, and proven their ends.
	begun, proven []Entry
}

func newWorld(t *testing.T) *world {
	t.Helper()
	catalogued, err := os.ReadFile("../../api/generated/k10.errors.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	made := &world{
		t: t, budget: 100, answers: map[string]answer{}, broken: map[string]error{},
		says: map[string]func(context.Context, func(Part) error) error{},
	}
	made.Engine = &Engine{
		Health: health.NewProviders(), Carrier: made, Budgets: made, Chain: made,
		Masking: masking.Guard{Program: made}, Problems: problem.MustLoad("k10", catalogued),
	}
	return made
}

func (w *world) note(format string, values ...any) {
	w.protocol = append(w.protocol, fmt.Sprintf(format, values...))
}

// Find implements masking.Finder. It knows only Anna.
func (w *world) Find(_ context.Context, texts []string) ([][]masking.Finding, error) {
	w.note("mask")
	found := make([][]masking.Finding, len(texts))
	for index, text := range texts {
		for place := range len(text) {
			if strings.HasPrefix(text[place:], "Anna") {
				found[index] = append(found[index], masking.Finding{Start: place, End: place + 4, Kind: "PERSON"})
			}
		}
	}
	return found, w.broken["mask"]
}

// Generate implements Carrier.
func (w *world) Generate(
	ctx context.Context, offer routing.Offer, question Question, take func(Part) error,
) (End, error) {
	w.note("call %s", offer.Model.ID)
	w.question = question
	if says := w.says[offer.Model.ID]; says != nil {
		if err := says(ctx, take); err != nil {
			return End{}, err
		}
	}
	return End{FinishReason: "stop", Tokens: &Tokens{Input: 1_000, Output: 10}}, nil
}

// Embed implements Carrier.
func (w *world) Embed(ctx context.Context, offer routing.Offer, texts []string) (Vectors, error) {
	w.note("call %s", offer.Model.ID)
	w.texts = texts
	if fails := w.answers[offer.Model.ID]; fails != nil {
		return Vectors{}, fails(ctx)
	}
	return Vectors{Vectors: [][]float32{{1}}, Tokens: &Tokens{Input: 1_000}}, nil
}

// Rerank implements Carrier.
func (w *world) Rerank(_ context.Context, offer routing.Offer, wanted Reranking) (Scores, error) {
	w.note("call %s", offer.Model.ID)
	return Scores{Scores: make([]float64, len(wanted.Documents))}, nil
}

// Reserve, Commit and Release implement Budgets.
func (w *world) Reserve(_ context.Context, estimate Estimate) (wire.ID, bool, error) {
	w.note("reserve %g for %s", estimate.Cents, estimate.Model)
	return wire.NewID(), estimate.Cents <= w.budget, w.broken["reserve"]
}

func (w *world) Commit(ctx context.Context, _ wire.ID, bill Bill) {
	w.note("commit %g for %s", bill.Cents, bill.Model)
	w.lasts(ctx)
}

func (w *world) Release(ctx context.Context, _ wire.ID) {
	w.note("release")
	w.lasts(ctx)
}

// Begin implements Chain.
func (w *world) Begin(ctx context.Context, entry Entry) (wire.EvidenceRef, error) {
	w.note("begin %s", entry.Model)
	if w.writing != nil {
		w.writing()
	}
	w.lasts(ctx)
	w.begun = append(w.begun, entry)
	return placeOf(entry), w.broken["begin "+entry.Model]
}

// placeOf returns where the chain of the tests has the entry before a call.
func placeOf(entry Entry) wire.EvidenceRef {
	return wire.EvidenceRef{Sequence: 100, Hash: wire.SHA256([]byte(entry.Model))}
}

// End implements Chain. When it takes nothing for a token, it still takes what K10 writes on its own
// account.
func (w *world) End(ctx context.Context, entries []Entry, step *steps.Entry) ([]wire.EvidenceRef, error) {
	var results []string
	for _, entry := range entries {
		results = append(results, entry.Model+":"+string(entry.Result))
	}
	if step != nil {
		results = append(results, "step:"+step.Result)
	}
	proofs := make([]wire.EvidenceRef, len(results))
	for index := range proofs {
		proofs[index] = wire.EvidenceRef{Sequence: uint64(index + 1)}
	}
	account, broken := "", w.broken["prove"]
	if call, _ := callctx.From(ctx); errors.Is(broken, ErrToken) && call.Token == nil {
		account, broken = "alone ", nil
	}
	w.note("prove %s%s", account, strings.Join(results, " "))
	w.lasts(ctx)
	w.proven = entries
	return proofs, broken
}

// lasts checks that the end of a call does not end what has to be done after it.
func (w *world) lasts(ctx context.Context) {
	if ctx.Err() != nil {
		w.t.Errorf("after the call: %v", ctx.Err())
	}
}

// fails is the answer of a provider that fails for a reason.
func (w *world) fails(reason string, options ...problem.Option) answer {
	return func(context.Context) error { return w.Problems.New(reason, options...) }
}

// hangs is the answer of a provider that says nothing until K10 gives up.
func (w *world) hangs(ctx context.Context) error {
	<-ctx.Done()
	return w.Problems.New("unavailable.providers", problem.WithCause(ctx.Err()))
}

// candidate is a model that costs so many cents for the call of the tests.
func candidate(id string, cents float64, classes ...string) routing.Candidate {
	if len(classes) == 0 {
		classes = []string{"internal", "restricted"}
	}
	return routing.Candidate{Cost: cents, Offer: routing.Offer{
		Model:    catalogue.Model{ID: id, Prices: catalogue.Prices{InputPerMTok: cents * 1_000}},
		Provider: catalogue.Provider{ID: "of-" + id}, DataClasses: classes,
	}}
}

// embed lets the candidates work on a call and returns the code of the error.
func (w *world) embed(ctx context.Context, candidates ...routing.Candidate) (*Done, string) {
	w.t.Helper()
	w.protocol, w.begun, w.proven = nil, nil, nil
	vectors, done, err := w.Engine.Embed(ctx, &Plan{
		call:  Call{Call: routing.Call{Task: "embed", DataClass: "internal", Input: 1_000}, Step: w.step},
		route: routing.Route{Candidates: candidates, Rules: "works@3"},
	}, []string{"text of Anna"})
	if (err == nil) != (len(vectors) == 1) {
		w.t.Errorf("%d vectors with the error %v", len(vectors), err)
	}
	if err == nil {
		return done, ""
	}
	failure, known := problem.As(err)
	if !known {
		w.t.Fatal(err)
	}
	return nil, failure.Code
}

func (w *world) expect(protocol ...string) {
	w.t.Helper()
	if !slices.Equal(w.protocol, protocol) {
		w.t.Errorf("happened\n%s\nexpected\n%s", strings.Join(w.protocol, "\n"), strings.Join(protocol, "\n"))
	}
}
