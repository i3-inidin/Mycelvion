// Package decision asks K03 whether the person behind a call may do something (K03 LLD; contract
// k03.decision.v1). K03 takes person, agent and delegation from the forwarded token. Without an
// answer nothing is allowed.
package decision

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	timeout = 2 * time.Second
	allow   = "allow"
	// maxBatch is the number of resources K03 decides in one call.
	maxBatch = 1000
)

//go:embed generated/k03.decision.v1.json
var decisionContract []byte

// Contract is the interface of K03.
var Contract = contract.MustLoad(decisionContract)

// Provider describes K03 for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k03", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// Resource is what the person wants to use.
type Resource struct {
	// Type is an entity type of the policy schema, e.g. KnowledgeSpace.
	Type string `json:"type"`
	ID   string `json:"id"`
	// Attributes are those the caller knows; K03 adds the rest.
	Attributes map[string]any `json:"attributes,omitzero"`
}

// Question is an action on one resource. It has every member of the contract: one that is missing
// here could be the one that restricts.
type Question struct {
	Action    string   `json:"action"`
	Resource  Resource `json:"resource"`
	DataClass string   `json:"data_class,omitzero"`
	// ActionType is the type behind an action that stands for many: of a package (package.write,
	// .change and .delete) or of what waits for an approval.
	ActionType   string   `json:"action_type,omitzero"`
	AmountCents  int64    `json:"amount_cents,omitzero"`
	SecondPerson bool     `json:"second_person,omitzero"`
	Session      *Session `json:"session,omitzero"`
	// Channel is the way of the request into the installation, if the caller knows it.
	Channel   string  `json:"channel,omitzero"`
	TaskGrant wire.ID `json:"task_grant,omitzero"`
}

// BatchQuestion is one action on many resources; the other members apply to every one.
type BatchQuestion struct {
	Action       string     `json:"action"`
	Items        []Resource `json:"items"`
	DataClass    string     `json:"data_class,omitzero"`
	ActionType   string     `json:"action_type,omitzero"`
	SecondPerson bool       `json:"second_person,omitzero"`
	Session      *Session   `json:"session,omitzero"`
}

// Decision is the answer of K03 with the entry that proves it.
type Decision struct {
	ID            wire.ID          `json:"id"`
	Result        string           `json:"result"`
	Rules         []string         `json:"rules"`
	PolicyVersion string           `json:"policy_version"`
	ValidUntil    wire.Timestamp   `json:"valid_until"`
	Evidence      wire.EvidenceRef `json:"evidence"`
}

// Allowed reports whether the action may take place.
func (d Decision) Allowed() bool { return d.Result == allow }

// Batch is the answer for many resources: one result per resource, in their order.
type Batch struct {
	ID            wire.ID          `json:"id"`
	Results       []bool           `json:"results"`
	Rules         [][]string       `json:"rules"`
	PolicyVersion string           `json:"policy_version"`
	Evidence      wire.EvidenceRef `json:"evidence"`
}

// Client asks for decisions.
type Client struct {
	calls     *client.Client
	catalogue *problem.Catalogue
}

// NewClient returns a client of K03. The calls are for Provider and need a source of tokens.
func NewClient(calls *client.Client, catalogue *problem.Catalogue) *Client {
	return &Client{calls: calls, catalogue: catalogue}
}

// Decide returns the decision. A denial is a decision and no error.
func (c *Client) Decide(ctx context.Context, question Question) (Decision, error) {
	var decided Decision
	if _, err := c.calls.Call(ctx, "decide", client.Input{Body: question}, &decided); err != nil {
		return Decision{}, err
	}
	return decided, nil
}

// Require returns nil only when the action is allowed. A denial becomes forbidden.denied with the
// entry of K03, so the component writes no second one.
func (c *Client) Require(ctx context.Context, question Question) error {
	decided, err := c.Decide(ctx, question)
	if err != nil {
		return err
	}
	if !decided.Allowed() {
		return c.catalogue.New("forbidden.denied", problem.WithEvidence(decided.Evidence),
			problem.WithCause(fmt.Errorf("k03 decision %s denies %s", decided.ID, question.Action)))
	}
	return nil
}

// DecideAll decides an action for many resources with the same policy version (I-04).
func (c *Client) DecideAll(ctx context.Context, action string, resources []Resource) (Batch, error) {
	return c.DecideBatch(ctx, BatchQuestion{Action: action, Items: resources})
}

// DecideBatch is DecideAll for a question with more than an action, such as a data class.
func (c *Client) DecideBatch(ctx context.Context, question BatchQuestion) (Batch, error) {
	asked := len(question.Items)
	if asked == 0 || asked > maxBatch {
		return Batch{}, c.catalogue.New("internal.unexpected",
			problem.WithCause(fmt.Errorf("decision for %d resources", asked)))
	}
	var decided Batch
	if _, err := c.calls.Call(ctx, "decideBatch", client.Input{Body: question}, &decided); err != nil {
		return Batch{}, err
	}
	if len(decided.Results) != asked {
		return Batch{}, c.catalogue.New("internal.bad_response",
			problem.WithCause(fmt.Errorf("k03 decided %d of %d resources", len(decided.Results), asked)))
	}
	return decided, nil
}
