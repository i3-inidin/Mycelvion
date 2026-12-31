// Stand-in for K03: it decides as the test says. What the test does not allow is denied.

package trusttest

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

//go:embed generated/k03.catalogues.v1.json
var shippedCatalogues []byte

// Asked is a question with who asked it for whom.
type Asked struct {
	decision.Question
	// Caller is the component that asked.
	Caller string
	// Subject and Acting come from the forwarded token.
	Subject, Acting wire.Pseudonym
}

// Rules decides about access.
type Rules struct {
	// Address is where the stand-in listens.
	Address string

	catalogue *problem.Catalogue
	mu        sync.Mutex
	allows    func(Asked) bool
	asked     []Asked
	failure   string
	published []byte
}

// startRules starts the stand-in; it denies everything.
func startRules(kernel *Kernel) *Rules {
	kernel.t.Helper()
	var shipped struct {
		Content jsontext.Value `json:"content"`
	}
	if err := json.Unmarshal(shippedCatalogues, &shipped); err != nil {
		kernel.t.Fatal(err)
	}
	rules := &Rules{catalogue: servicetest.Catalogue(kernel.t, "k03"), published: shipped.Content}
	rules.Address = kernel.serve("k03", decision.Contract, server.Handlers{
		"decide": rules.decide, "decideBatch": rules.decideBatch, "getCatalogues": rules.getCatalogues,
	})
	return rules
}

// Allow sets what is allowed from now on.
func (r *Rules) Allow(allows func(Asked) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.allows = allows
}

// Fail lets every question fail with a reason such as halted.provider; an empty reason ends that.
func (r *Rules) Fail(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failure = reason
}

// Asked returns the questions so far; one about many resources counts once for each.
func (r *Rules) Asked() []Asked {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.asked)
}

// answer decides about a question.
func (r *Rules) answer(request *server.Request, question decision.Question) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failure != "" {
		return false, r.catalogue.New(r.failure)
	}
	token := request.Call.Token
	asked := Asked{question, request.Call.Caller, token.Subject, token.Acting()}
	r.asked = append(r.asked, asked)
	return r.allows != nil && r.allows(asked), nil
}

// decide answers one question.
func (r *Rules) decide(_ context.Context, request *server.Request) (*server.Answer, error) {
	var question decision.Question
	if err := request.Decode(&question); err != nil {
		return nil, err
	}
	allowed, err := r.answer(request, question)
	if err != nil {
		return nil, err
	}
	result := "deny"
	if allowed {
		result = "allow"
	}
	return server.JSON(http.StatusOK, map[string]any{
		"id": wire.NewID(), "result": result, "rules": []string{"test"}, "policy_version": "test-1",
		"valid_until": wire.At(time.Now().Add(10 * time.Second)), "evidence": r.place(),
	}), nil
}

// decideBatch answers a question about many resources.
func (r *Rules) decideBatch(_ context.Context, request *server.Request) (*server.Answer, error) {
	var batch decision.BatchQuestion
	if err := request.Decode(&batch); err != nil {
		return nil, err
	}
	results := make([]bool, len(batch.Items))
	for index, resource := range batch.Items {
		allowed, err := r.answer(request, decision.Question{
			Action: batch.Action, Resource: resource, DataClass: batch.DataClass, ActionType: batch.ActionType,
			SecondPerson: batch.SecondPerson, Session: batch.Session,
		})
		if err != nil {
			return nil, err
		}
		results[index] = allowed
	}
	return server.JSON(http.StatusOK, map[string]any{
		"id": wire.NewID(), "results": results, "policy_version": "test-1", "evidence": r.place(),
	}), nil
}

// getCatalogues answers with the catalogues as they are shipped, or that the caller has them.
func (r *Rules) getCatalogues(_ context.Context, request *server.Request) (*server.Answer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failure != "" {
		return nil, r.catalogue.New(r.failure)
	}
	tag := `"` + string(wire.SHA256(r.published)) + `"`
	if request.Header.Get("If-None-Match") == tag {
		return server.Empty(http.StatusNotModified), nil
	}
	answer := &server.Answer{Status: http.StatusOK, Raw: r.published, MediaType: "application/json"}
	return answer.WithHeader("ETag", tag), nil
}

// place returns a reference as K03 returns it for its own entry. The stand-in writes none.
func (r *Rules) place() wire.EvidenceRef {
	r.mu.Lock()
	defer r.mu.Unlock()
	return wire.EvidenceRef{Sequence: uint64(len(r.asked)), Hash: some(len(r.asked))}
}
