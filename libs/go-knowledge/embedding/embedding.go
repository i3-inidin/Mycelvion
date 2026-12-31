// Package embedding gets the vectors of texts from the model gateway K10 (contract k10.model.v1), which
// decides whether a model may have texts of a class, masks what it must not see and proves every call.
package embedding

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

// timeout is as long as K10 itself tries.
const timeout = 2 * time.Minute

//go:embed generated/k10.model.v1.json
var description []byte

// Contract is the interface of K10.
var Contract = contract.MustLoad(description)

// Provider describes K10 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k10", Address: address, Contract: Contract, Timeout: timeout}
}

// Models are the embedding models that K10 has.
type Models struct {
	calls    *client.Client
	problems *problem.Catalogue
}

// New returns the models behind a client of K10.
func New(calls *client.Client, problems *problem.Catalogue) *Models {
	return &Models{calls, problems}
}

// request is the body of a request for vectors.
type request struct {
	Inputs    []string `json:"inputs"`
	DataClass string   `json:"data_class"`
	Model     string   `json:"model,omitzero"`
}

// result is the part of the answer that K09 needs.
type result struct {
	Model      string      `json:"model"`
	Dimensions int         `json:"dimensions"`
	Vectors    [][]float32 `json:"vectors"`
}

// Embed returns the vectors of texts of a data class, on behalf of whoever is behind the call. Without a
// model K10 chooses one that may have texts of this class; a model that is named is never replaced by
// another one.
func (m *Models) Embed(ctx context.Context, model, class string, texts []string) (*knowledge.Vectors, error) {
	var made result
	_, err := m.calls.Call(ctx, "embed", client.Input{Body: request{texts, class, model}}, &made)
	if err != nil {
		return nil, err
	}
	if err := made.fits(model, len(texts)); err != nil {
		return nil, m.problems.New("internal.bad_response", problem.WithCause(err))
	}
	return &knowledge.Vectors{Model: made.Model, Each: made.Vectors}, nil
}

// fits checks that the answer has what was asked for. Vectors that do not belong together would lead to
// wrong passages, and nobody would see why.
func (r result) fits(model string, texts int) error {
	switch {
	case r.Model == "" || (model != "" && r.Model != model):
		return fmt.Errorf("vectors of the model %.80q instead of %.80q", r.Model, model)
	case len(r.Vectors) != texts:
		return fmt.Errorf("%d vectors for %d texts", len(r.Vectors), texts)
	}
	for _, vector := range r.Vectors {
		if len(vector) == 0 || len(vector) != r.Dimensions {
			return fmt.Errorf("a vector of %d numbers instead of %d", len(vector), r.Dimensions)
		}
	}
	return nil
}
