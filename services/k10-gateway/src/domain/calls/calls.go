// Package calls carries out the calls to models (K10 LLD 3.3 to 3.6). It tries the candidates in their
// order within the budget, ends what takes too long, and proves what every provider gets. It asks
// other components through ports and does no I/O itself.
package calls

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/steps"
)

// Tokens are the tokens of a call.
type Tokens struct {
	Input  int `json:"input"`
	Output int `json:"output"`
}

// Vectors is what an embedding model answers: one vector for each text, in the order of the texts.
type Vectors struct {
	Vectors [][]float32
	// Tokens are missing when the provider gave no numbers.
	Tokens *Tokens
}

// Reranking is a query with the documents that can answer it.
type Reranking struct {
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
}

// Scores is what a model answers that reads a query with each document: one score for each document, in
// their order.
type Scores struct {
	Scores []float64
	// Tokens are missing when the provider gave no numbers.
	Tokens *Tokens
}

// Carrier hands a call to the unit that calls the providers. Its errors are problems of K10, and their
// codes say what failed (K10 LLD 1.2).
type Carrier interface {
	// Generate hands on every part of an answer as it comes and returns how the answer ended. An
	// error of the function that takes the parts ends the call.
	Generate(ctx context.Context, offer routing.Offer, question Question, take func(Part) error) (End, error)
	Embed(ctx context.Context, offer routing.Offer, texts []string) (Vectors, error)
	Rerank(ctx context.Context, offer routing.Offer, wanted Reranking) (Scores, error)
}

// Estimate is what a call may cost at most.
type Estimate struct {
	// Cents are cents of a euro with fractions.
	Cents       float64
	Task, Model string
	// Lease is how long the amount stays free for the call.
	Lease time.Duration
}

// Bill is what a call has really cost.
type Bill struct {
	Cents  float64
	Model  string
	Tokens Tokens
}

// Budgets keeps the budgets of areas, groups, people and agents (K16).
type Budgets interface {
	// Reserve keeps an amount free, or returns false when a budget does not allow it.
	Reserve(ctx context.Context, estimate Estimate) (id wire.ID, granted bool, err error)
	// Commit says what the call of a reservation has cost, and Release that it has cost nothing. The
	// answer of the model exists by then and is paid for, so a failure of K16 changes nothing for the
	// caller (K10 LLD 7); the adapter reports it to the operator.
	Commit(ctx context.Context, id wire.ID, bill Bill)
	Release(ctx context.Context, id wire.ID)
}

// ErrToken is in the error of a Chain that takes nothing more for the token behind a call, for example
// because the access of the person has ended meanwhile.
var ErrToken = errors.New("the token behind the call does not count any more")

// Chain is the evidence chain.
type Chain interface {
	// Begin writes that a provider gets a call.
	Begin(ctx context.Context, entry Entry) (wire.EvidenceRef, error)
	// End writes what became of the call at each provider: all entries or none. The entry about the step of
	// an agent, if there is one, comes last.
	End(ctx context.Context, ends []Entry, step *steps.Entry) ([]wire.EvidenceRef, error)
}

// Catalogue has the providers and models of the installation, with the rules of an area.
type Catalogue interface {
	Read(ctx context.Context, area wire.Area) (*catalogue.View, error)
}

// Usage is what an answer has used, as the caller gets it.
type Usage struct {
	Input  int     `json:"input_tokens"`
	Output int     `json:"output_tokens"`
	Cents  float64 `json:"cost_cents"`
	// Estimated says that the provider gave no number of tokens.
	Estimated bool `json:"estimated,omitzero"`
}

// Done says which model has given an answer, and what that has used.
type Done struct {
	Model, Provider string
	Usage           Usage
	// Masked says that personal data was replaced before the call.
	Masked bool
	// Fallbacks counts the models that were tried before this one.
	Fallbacks int
	Evidence  wire.EvidenceRef
}
