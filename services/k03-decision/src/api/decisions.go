// Questions and their answers (operations decide and decideBatch).

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// question has the members of DecisionRequest and BatchRequest. Which of them a request can have
// was checked against the contract before.
type question struct {
	Action       string        `json:"action"`
	Resource     resource      `json:"resource"`
	Items        []resource    `json:"items"`
	DataClass    string        `json:"data_class"`
	AmountCents  *int64        `json:"amount_cents"`
	SecondPerson *bool         `json:"second_person"`
	ActionType   string        `json:"action_type"`
	Session      *sessionFlags `json:"session"`
	Channel      string        `json:"channel"`
}

// resource is Resource of the contract.
type resource struct {
	Type       string         `json:"type"`
	ID         string         `json:"id"`
	Attributes map[string]any `json:"attributes"`
}

// sessionFlags is SessionFlags of the contract.
type sessionFlags struct {
	UntrustedInput bool `json:"untrusted_input"`
	SensitiveData  bool `json:"sensitive_data"`
	ExternalEffect bool `json:"external_effect"`
}

// decided is Decision of the contract.
type decided struct {
	ID            wire.ID          `json:"id"`
	Result        string           `json:"result"`
	Step          decision.Step    `json:"step,omitzero"`
	Reason        decision.Reason  `json:"reason,omitzero"`
	Rules         []string         `json:"rules"`
	PolicyVersion string           `json:"policy_version"`
	ValidUntil    wire.Timestamp   `json:"valid_until,omitzero"`
	Evidence      wire.EvidenceRef `json:"evidence"`
}

// decidedBatch is BatchDecision of the contract.
type decidedBatch struct {
	ID            wire.ID          `json:"id"`
	Results       []bool           `json:"results"`
	Rules         [][]string       `json:"rules"`
	Step          decision.Step    `json:"step,omitzero"`
	Reason        decision.Reason  `json:"reason,omitzero"`
	PolicyVersion string           `json:"policy_version"`
	Evidence      wire.EvidenceRef `json:"evidence"`
}

// decide answers a question about one resource.
func (a *Answers) decide(ctx context.Context, request *server.Request) (*server.Answer, error) {
	made, err := a.ask(ctx, request, false)
	if err != nil {
		return nil, err
	}
	finding := made.Findings[0]
	answer := decided{
		ID: made.ID, Result: resultOf(finding), Step: finding.Step, Reason: finding.Reason, Rules: finding.Rules,
		PolicyVersion: made.PolicyVersion, Evidence: made.Evidence,
	}
	if !made.ReusableUntil.IsZero() {
		answer.ValidUntil = wire.At(made.ReusableUntil)
	}
	return server.JSON(http.StatusOK, answer), nil
}

// resultOf returns a finding in the words of the contract.
func resultOf(finding decision.Finding) string {
	if finding.Allowed {
		return "allow"
	}
	return "deny"
}

// decideBatch answers a question about many resources.
func (a *Answers) decideBatch(ctx context.Context, request *server.Request) (*server.Answer, error) {
	made, err := a.ask(ctx, request, true)
	if err != nil {
		return nil, err
	}
	answer := decidedBatch{
		ID: made.ID, Results: make([]bool, len(made.Findings)), Rules: make([][]string, len(made.Findings)),
		PolicyVersion: made.PolicyVersion, Evidence: made.Evidence,
	}
	for index, finding := range made.Findings {
		answer.Results[index], answer.Rules[index] = finding.Allowed, finding.Rules
	}
	if common, all := made.Common(); all {
		answer.Step, answer.Reason = common.Step, common.Reason
	}
	return server.JSON(http.StatusOK, answer), nil
}

// ask reads the question of a request and lets the engine decide it.
func (a *Answers) ask(ctx context.Context, request *server.Request, batch bool) (decision.Decision, error) {
	var asked question
	if err := request.Decode(&asked); err != nil {
		return decision.Decision{}, err
	}
	made, err := a.Decider.Decide(ctx, request.Call, asked.convert(batch))
	var misunderstood *decision.Misunderstood
	if errors.As(err, &misunderstood) {
		place := "resource"
		if batch {
			place = fmt.Sprintf("items[%d]", misunderstood.Resource)
		}
		err = Catalogue.New("invalid.request",
			problem.WithDetail(place+": "+misunderstood.Reason), problem.WithCause(err))
	}
	return made, refuse(err)
}

// convert returns the question as the engine takes it.
func (q question) convert(batch bool) decision.Question {
	if !batch {
		q.Items = []resource{q.Resource}
	}
	asked := decision.Question{
		Action: q.Action, Batch: batch, Resources: make([]decision.Resource, len(q.Items)),
		DataClass: q.DataClass, ActionType: q.ActionType, Channel: q.Channel, AmountCents: q.AmountCents,
		SecondPerson: q.SecondPerson,
	}
	for index, each := range q.Items {
		asked.Resources[index] = decision.Resource(each)
	}
	if q.Session != nil {
		flags := policy.Session(*q.Session)
		asked.Session = &flags
	}
	return asked
}
