// Stand-in for K03: it decides as the test says. What the test does not allow is denied, and so is what the real
// K03 denies in every installation because of the purpose.

package trusttest

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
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
	// Purpose is that of the call.
	Purpose string
	// Denied is why the purpose rules this question out, or nothing. Then it is denied, whatever the test allows.
	Denied string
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
	// shipped is what published says.
	shipped *catalogue.Catalogue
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
	known, err := catalogue.Read(shipped.Content)
	if err != nil {
		kernel.t.Fatal(err)
	}
	rules := &Rules{
		catalogue: servicetest.Catalogue(kernel.t, "k03"), published: shipped.Content, shipped: known,
	}
	rules.Address = kernel.serve("k03", decision.Contract, server.Handlers{
		"decide": rules.decide, "decideBatch": rules.decideBatch, "getCatalogues": rules.getCatalogues,
	})
	return rules
}

// Allow sets what is allowed from now on, as far as the purpose of a question does not rule it out.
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
	call := request.Call
	asked := Asked{
		Question: question, Caller: call.Caller, Subject: call.Token.Subject, Acting: call.Token.Acting(),
		Purpose: call.Purpose, Denied: r.ruledOut(&call, question),
	}
	r.asked = append(r.asked, asked)
	return asked.Denied == "" && r.allows != nil && r.allows(asked), nil
}

// ruledOut says why no person and no agent gets what a question is about under its purpose, or nothing. An
// installation can narrow the shipped purposes and never widen them, so this holds everywhere: step 1 of a
// decision, which knows no system.*, and the shipped rules baseline.purpose.* (K03 LLD 3.1 and 6). The one for
// agent-test is left out, because only the tests of K08 and K06 need it.
func (r *Rules) ruledOut(call *callctx.Call, question decision.Question) string {
	purpose, known := r.shipped.Purpose(call.Purpose)
	if !known {
		return "K03 knows no purpose " + call.Purpose
	}
	if _, acts := call.Token.Agent(); acts && !purpose.AgentsAllowed {
		return "no agent acts under " + purpose.ID
	}
	component, _, _ := strings.Cut(call.Caller, "-")
	if (component == "k11" || component == "k19") && !slices.Contains(purpose.Paths, "h") {
		return "nothing acts under " + purpose.ID
	}
	class, classified := question.Resource.Attributes["data_class"].(string)
	if classified && !slices.Contains(purpose.DataClasses, class) {
		return purpose.ID + " is not for the data class " + class
	}
	return ""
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
