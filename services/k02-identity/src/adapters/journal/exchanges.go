// Decisions about tokens in the evidence chain.

package journal

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// Exchanges writes decisions about tokens. Their result must not leave before the entry is durable
// (I-03), so they do not go through the outbox.
type Exchanges struct{ chain *evidence.Writer }

// NewExchanges returns a writer over the evidence chain.
func NewExchanges(chain *evidence.Writer) *Exchanges {
	return &Exchanges{chain}
}

// exchange has the fields of k02.token.exchange (contract k13.event-types.v1).
type exchange struct {
	Grant     string         `json:"grant"`
	Result    string         `json:"result"`
	Reason    tokens.Reason  `json:"reason,omitzero"`
	Audience  string         `json:"audience,omitzero"`
	ScopeHash wire.Hash      `json:"scope_hash,omitzero"`
	ID        wire.ID        `json:"jti,omitzero"`
	Expires   wire.Timestamp `json:"expires,omitzero"`
}

// Exchanged implements tokens.Records.
func (e *Exchanges) Exchanged(ctx context.Context, decision tokens.Decision) (wire.EvidenceRef, error) {
	fields := exchange{
		Grant: decision.Grant, Result: "refused", Reason: decision.Reason, Audience: decision.Audience,
	}
	if scope := decision.Scope.String(); scope != "" {
		fields.ScopeHash = wire.SHA256([]byte(scope))
	}
	if token := decision.Token; token != nil {
		fields.Result, fields.ID, fields.Expires = "issued", token.ID, wire.At(time.Unix(token.Expires, 0))
	}
	return e.chain.Write(ctx, evidence.Entry{
		Type: "k02.token.exchange", Principal: decision.Principal, Fields: fields,
	})
}
