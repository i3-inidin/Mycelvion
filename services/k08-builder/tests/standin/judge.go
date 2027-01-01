// Stand-in for K10: a test says what the judges answer.

package standin

import (
	"cmp"
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/judge"
)

//go:embed generated/k10.errors.v1.json
var modelErrors []byte

// QuestionCost is what one question to a judge costs, in cents.
const QuestionCost = 0.25

// Verdict is the answer of a judge to one question.
type Verdict struct {
	Points int
	// Text stands in place of the whole answer, Reason is an error in its place, and Model is the one that answers
	// if it is not the one that was asked.
	Text   string
	Reason string
	Model  string
}

// Asked is a question to a judge as K10 gets it.
type Asked struct {
	Class    string `json:"data_class"`
	Routing  string `json:"routing"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
	Context []struct {
		Text string `json:"text"`
	} `json:"context"`

	// Subject is the one of the token.
	Subject wire.Pseudonym `json:"-"`
	Purpose string         `json:"-"`
}

// Judge stands in for K10.
type Judge struct {
	// Address is where the stand-in listens.
	Address string

	catalogue *problem.Catalogue
	// purposes are those of K03, which K10 asks under the purpose of every call.
	purposes *catalogue.Catalogue

	mu       sync.Mutex
	verdicts []Verdict
	asked    []Asked
}

// StartJudge serves a K10 whose models are content with everything.
func StartJudge(t *testing.T, kernel *trusttest.Kernel) *Judge {
	t.Helper()
	made := &Judge{
		catalogue: problem.MustLoad("k10", modelErrors), purposes: purposes(t, kernel),
		verdicts: []Verdict{{Points: 5}},
	}
	made.Address = kernel.Serve("k10", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k10"),
		Provided: []server.Provided{{Contract: judge.Contract, Handlers: server.Handlers{"generate": made.generate}}},
	})
	return made
}

// purposes returns the catalogues as the product ships them.
func purposes(t *testing.T, kernel *trusttest.Kernel) *catalogue.Catalogue {
	t.Helper()
	ctx, end := callctx.With(t.Context(), callctx.NewCall("system.catalogues"))
	defer end()
	calls := kernel.Client("k10", decision.Provider(kernel.Rules.Address), nil)
	answer, err := calls.Call(ctx, "getCatalogues", client.Input{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	shipped, err := catalogue.Read(answer.Body)
	if err != nil {
		t.Fatal(err)
	}
	return shipped
}

// Say sets the answers to the next questions. The last one stays from then on.
func (j *Judge) Say(verdicts ...Verdict) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.verdicts = verdicts
}

// Asked returns the questions so far.
func (j *Judge) Asked() []Asked {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.asked)
}

// generate answers a question. K03 lets nobody use a model under a purpose that it does not know, or with data that
// the purpose does not allow.
func (j *Judge) generate(_ context.Context, request *server.Request) (*server.Answer, error) {
	asked := Asked{Subject: request.Call.Token.Subject, Purpose: request.Call.Purpose}
	if err := request.Decode(&asked); err != nil {
		return nil, err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.asked = append(j.asked, asked)
	purpose, known := j.purposes.Purpose(asked.Purpose)
	if !known || !slices.Contains(purpose.DataClasses, asked.Class) {
		return nil, j.catalogue.New("forbidden.no_model")
	}
	said := j.verdicts[0]
	if len(j.verdicts) > 1 {
		j.verdicts = j.verdicts[1:]
	}
	if said.Reason != "" {
		return nil, j.catalogue.New(said.Reason)
	}
	text := cmp.Or(said.Text, fmt.Sprintf(`{"reason": "It is worth %d.", "points": %[1]d}`, said.Points))
	return server.JSON(http.StatusOK, map[string]any{
		"model": cmp.Or(said.Model, strings.TrimPrefix(asked.Routing, "fixed:")), "provider": "test",
		"output":        []map[string]any{{"role": "assistant", "content": text}},
		"finish_reason": "stop", "masked": false, "fallbacks": 0,
		"usage":    map[string]any{"input_tokens": 10, "output_tokens": 5, "cost_cents": QuestionCost},
		"evidence": wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte(text))},
	}), nil
}
