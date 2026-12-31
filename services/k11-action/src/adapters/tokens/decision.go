// The signed decision (K11 LLD 3.3; contract k11.decision.v1).

package tokens

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

const (
	// Purpose is the purpose of K18 under which K11 signs decisions.
	Purpose = "k11.decision"
	// kind is the type of a decision in its header.
	kind = "mycelvion-decision+jwt"
	// valid is how long K19 takes a decision.
	valid = time.Minute
)

var (
	//go:embed generated/k11.decision.v1.json
	decisionText []byte

	// Decision is the form of a signed decision.
	Decision = contract.MustLoad(decisionText)
)

// claims are what K11 says about an action that has passed every step.
type claims struct {
	ID          wire.ID         `json:"jti"`
	IssuedAt    int64           `json:"iat"`
	Expires     int64           `json:"exp"`
	Result      rulebook.Result `json:"result"`
	Declaration wire.ID         `json:"declaration"`
	Subject     wire.Pseudonym  `json:"sub"`
	Acting      wire.Pseudonym  `json:"act,omitzero"`
	Delegation  wire.ID         `json:"del,omitzero"`
	Area        wire.Area       `json:"area"`
	Purpose     string          `json:"purpose"`
	Step        callctx.Step    `json:"stp"`
	Action      string          `json:"action"`
	Tool        string          `json:"tool"`
	Target      string          `json:"target"`
	Mode        string          `json:"mode"`
	Parameters  wire.Hash       `json:"params"`
	Lifetime    int64           `json:"lifetime_s"`
	Access      wire.ID         `json:"k03"`
	Reservation wire.ID         `json:"k16"`
	Approval    wire.ID         `json:"approval,omitzero"`
	Policy      string          `json:"policy"`
	Rulebook    string          `json:"rulebook"`
	Rules       []string        `json:"rules"`
}

// claimsOf returns what is signed for an order.
func claimsOf(order declaration.Order, now time.Time) (claims, error) {
	token, declared := order.Call.Token, order.Declaration
	if token == nil || token.Step == nil {
		return claims{}, errors.New("a declaration without its plan step gets no decision")
	}
	return claims{
		ID: wire.NewID(), IssuedAt: now.Unix(), Expires: now.Add(valid).Unix(), Result: declared.Decision.Result,
		Declaration: declared.ID, Subject: declared.Principal, Acting: declared.Acting, Delegation: declared.Delegation,
		Area: declared.Area, Purpose: declared.Purpose, Step: *token.Step,
		Action: declared.Action, Tool: declared.Tool, Target: declared.Target, Mode: order.Mode,
		Parameters: declared.Params, Lifetime: int64(order.Lifetime / time.Second),
		Access: order.Access.ID, Reservation: declared.Reservation, Approval: declared.Decision.Referral,
		Policy: order.Access.PolicyVersion, Rulebook: declared.Decision.Rulebook, Rules: declared.Decision.Rules,
	}, nil
}

// sign signs the decision about an order. One that does not match its contract is not signed; so K11 never
// signs a denial, because the contract only knows what is allowed.
func sign(ctx context.Context, signer jose.Signer, order declaration.Order, now time.Time) (string, error) {
	decided, err := claimsOf(order, now)
	if err != nil {
		return "", err
	}
	text, err := json.Marshal(decided)
	if err != nil {
		return "", fmt.Errorf("write a decision: %w", err)
	}
	if err := Decision.CheckDocument(text); err != nil {
		return "", fmt.Errorf("a decision that is none: %w", err)
	}
	signed, err := jose.SignCompact(ctx, signer, jose.Header{Type: kind}, text)
	if err != nil {
		return "", fmt.Errorf("sign a decision: %w", err)
	}
	return signed, nil
}
