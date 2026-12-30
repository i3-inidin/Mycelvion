// Package permits gets what an order or a release needs from other components: decisions of K03 and
// signatures of K18.
package permits

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/orders"
)

// Authority asks K03.
type Authority struct {
	Decisions *decision.Client
}

// Decide implements orders.Authority.
func (a Authority) Decide(ctx context.Context, question orders.Question) (orders.Verdict, error) {
	decided, err := a.Decisions.Decide(ctx, decision.Question{
		Action: string(question.Action), Resource: resource(question.Subject), SecondPerson: question.Second,
	})
	if err != nil {
		return orders.Verdict{}, refused(err)
	}
	return orders.Verdict{Allowed: decided.Allowed(), Decision: decided.ID, Evidence: decided.Evidence}, nil
}

// DecideAll implements orders.Authority.
func (a Authority) DecideAll(
	ctx context.Context, action orders.Action, subjects []orders.Subject,
) ([]bool, orders.Verdict, error) {
	resources := make([]decision.Resource, len(subjects))
	for index, subject := range subjects {
		resources[index] = resource(subject)
	}
	decided, err := a.Decisions.DecideAll(ctx, string(action), resources)
	if err != nil {
		return nil, orders.Verdict{}, refused(err)
	}
	return decided.Results, orders.Verdict{Decision: decided.ID, Evidence: decided.Evidence}, nil
}

// resource returns a subject in the form of K03 (K03 LLD 4.1). K14 does not know the area of an agent
// or a tool; only a halt of an area says it.
func resource(subject orders.Subject) decision.Resource {
	id, attributes := string(subject.Scope), map[string]any{"scope": string(subject.Scope)}
	if subject.Target != "" {
		id += "/" + subject.Target
	}
	if subject.Scope == halts.Area {
		attributes["area"] = subject.Target
	}
	return decision.Resource{Type: "HaltScope", ID: id, Attributes: attributes}
}

// refused tells a refusal from a missing decision: K02 has given no token for the person, or K03 has not
// taken the call.
func refused(err error) error {
	if found, known := problem.As(err); known && found.Class == problem.Forbidden {
		return &orders.Refused{Cause: err}
	}
	return err
}

// Signer signs at K18.
type Signer struct {
	Keys jose.DualSigner
}

// Sign implements orders.Signer.
func (s Signer) Sign(ctx context.Context, statement []byte) (jsontext.Value, error) {
	set, err := jose.SignSet(ctx, s.Keys, statement)
	if err != nil {
		return nil, fmt.Errorf("sign the release: %w", err)
	}
	return json.Marshal(set)
}
