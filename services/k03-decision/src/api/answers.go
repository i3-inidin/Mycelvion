// The operations of the unit.

package api

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
)

// Decider answers questions; decision.Engine does. An error is a halt or a *decision.Misunderstood.
type Decider interface {
	Decide(ctx context.Context, call callctx.Call, question decision.Question) (decision.Decision, error)
}

// Health is what the unit says about itself to everybody.
type Health struct {
	// State is ready, degraded or halted.
	State string
	// PolicyVersion covers the rules of all areas.
	PolicyVersion string
	// FactsAge is the age of the oldest facts in use.
	FactsAge time.Duration
}

// Answers has what the operations need.
type Answers struct {
	Decider Decider
	// Catalogues is the content of k03.catalogues.v1.
	Catalogues jsontext.Value
	Policies   Administration
	Reviews    Reviews
	Once       Once
	Health     func() Health
}

// Provided returns the contract with its handlers. Questions reach the engine during a halt too: it
// looks at the halt state itself, because ending a halt needs a decision. Components that start
// need the catalogues at any time.
func (a *Answers) Provided() server.Provided {
	return server.Provided{
		Contract: Decision,
		Handlers: server.Handlers{
			"decide": a.decide, "decideBatch": a.decideBatch, "getCatalogues": a.getCatalogues, "health": a.health,
			"listDecisions": a.listDecisions, "explainDecision": a.explainDecision,
			"listPolicySets": a.listPolicySets, "getPolicySet": a.getPolicySet, "policySetState": a.policySetState,
			"proposePolicySet": a.proposePolicySet, "approvePolicySet": a.approvePolicySet,
			"rejectPolicySet": a.rejectPolicySet, "activatePolicySet": a.activatePolicySet,
			"shadowReport": a.shadowReport,
		},
		DuringHalt: []string{"decide", "decideBatch", "getCatalogues"},
	}
}

// getCatalogues answers with the catalogues, or that the caller has the current ones.
func (a *Answers) getCatalogues(_ context.Context, request *server.Request) (*server.Answer, error) {
	tag := `"` + string(wire.SHA256(a.Catalogues)) + `"`
	answer := &server.Answer{Status: http.StatusOK, Raw: a.Catalogues, MediaType: "application/json"}
	for each := range strings.SplitSeq(request.Header.Get("If-None-Match"), ",") {
		if strings.TrimSpace(each) == tag {
			answer = server.Empty(http.StatusNotModified)
		}
	}
	return answer.WithHeader("ETag", tag).WithHeader("Cache-Control", "no-cache"), nil
}

// health answers how the unit is. Anybody can ask, so it gives no reasons; those are in the health
// report of the unit.
func (a *Answers) health(context.Context, *server.Request) (*server.Answer, error) {
	current := a.Health()
	return server.JSON(http.StatusOK, map[string]any{
		"state": current.State, "policy_version": current.PolicyVersion,
		"facts_age_ms": current.FactsAge.Milliseconds(),
	}), nil
}
