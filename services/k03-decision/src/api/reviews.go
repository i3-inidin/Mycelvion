// Decisions that were made before, for reviewers and for the person concerned (operations listDecisions
// and explainDecision).

package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/review"
)

// standardLimit is the number of decisions in a list when the caller names none.
const standardLimit = 100

// Reviews shows decisions to people who may see them; review.Reviews does.
type Reviews interface {
	List(ctx context.Context, call callctx.Call, run wire.ID, from uint64, limit int) ([]review.Past, error)
	Explain(ctx context.Context, call callctx.Call, run, id wire.ID) (*review.Explanation, error)
}

// pastDecision is PastDecision of the contract.
type pastDecision struct {
	ID            wire.ID          `json:"id"`
	Time          wire.Timestamp   `json:"time"`
	Principal     wire.Pseudonym   `json:"principal"`
	Actor         wire.Pseudonym   `json:"actor,omitzero"`
	Action        string           `json:"action"`
	Resource      string           `json:"resource"`
	Result        string           `json:"result"`
	Step          decision.Step    `json:"step,omitzero"`
	Reason        decision.Reason  `json:"reason,omitzero"`
	Rules         []string         `json:"rules"`
	PolicyVersion string           `json:"policy_version"`
	Evidence      wire.EvidenceRef `json:"evidence"`
}

// explanation is Explanation of the contract. The decisions of K16 and K11 are not in it: K03 can read
// only its own entries, and K13 does not show others to people yet.
type explanation struct {
	Decision pastDecision    `json:"decision"`
	Steps    []explainedStep `json:"steps"`
	Permits  []string        `json:"permits,omitempty"`
	Forbids  []string        `json:"forbids,omitempty"`
}

// explainedStep is a member of steps in an Explanation.
type explainedStep struct {
	Step    decision.Step   `json:"step"`
	Name    string          `json:"name"`
	Outcome review.Outcome  `json:"outcome"`
	Detail  decision.Reason `json:"detail,omitzero"`
}

// listDecisions answers with the decisions of a run.
func (a *Answers) listDecisions(ctx context.Context, request *server.Request) (*server.Answer, error) {
	limit, from := standardLimit, uint64(0)
	if text := request.Query.Get("limit"); text != "" {
		var err error
		if limit, err = strconv.Atoi(text); err != nil {
			return nil, Catalogue.New("invalid.request", problem.WithDetail("limit"), problem.WithCause(err))
		}
	}
	if text := request.Query.Get("after"); text != "" {
		// 63 bits, so that the next place in the chain is a number as well.
		after, err := strconv.ParseUint(text, 10, 63)
		if err != nil {
			return nil, Catalogue.New("invalid.request", problem.WithDetail("after"), problem.WithCause(err))
		}
		from = after + 1
	}
	found, err := a.Reviews.List(ctx, request.Call, wire.ID(request.Query.Get("run")), from, limit)
	if err != nil {
		return nil, refuse(err)
	}
	answer := make([]pastDecision, len(found))
	for index, past := range found {
		answer[index] = recall(past)
	}
	return server.JSON(http.StatusOK, answer), nil
}

// explainDecision answers with a decision and the outcome of every step.
func (a *Answers) explainDecision(ctx context.Context, request *server.Request) (*server.Answer, error) {
	run, id := wire.ID(request.Query.Get("run")), wire.ID(request.Path["decision"])
	found, err := a.Reviews.Explain(ctx, request.Call, run, id)
	if err != nil {
		return nil, refuse(err)
	}
	answer := explanation{Decision: recall(found.Past), Permits: found.Permits, Forbids: found.Forbids}
	for index, step := range decision.Steps {
		explained := explainedStep{Step: step, Name: step.String(), Outcome: found.Outcomes[index]}
		if explained.Outcome == review.Failed {
			explained.Detail = found.Reason
		}
		answer.Steps = append(answer.Steps, explained)
	}
	return server.JSON(http.StatusOK, answer), nil
}

// recall returns a decision in the form of the contract.
func recall(past review.Past) pastDecision {
	return pastDecision{
		ID: past.ID, Time: past.Time, Principal: past.Principal, Actor: past.Actor, Action: past.Action,
		Resource: past.Resource, Result: resultOf(past.Finding), Step: past.Step, Reason: past.Reason,
		Rules: past.Rules, PolicyVersion: past.PolicyVersion, Evidence: past.Evidence,
	}
}
