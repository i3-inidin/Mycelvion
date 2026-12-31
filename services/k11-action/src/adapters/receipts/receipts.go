// Package receipts signs what K11 is about to send to a tool (K11 LLD 4; contract k11.receipt.v1). A guardian
// compares the receipt with what arrives, and the observer with what the tool has written down.
package receipts

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

// Purpose is the purpose of K18 under which K11 signs receipts.
const Purpose = "k11.receipt"

var (
	//go:embed generated/k11.receipt.v1.json
	formText []byte

	// Form is the form of what a receipt says.
	Form = contract.MustLoad(formText)
)

// Receipts are those of one instance. It implements execution.Receipts.
type Receipts struct {
	signer  jose.DualSigner
	gateway string
}

// New returns the receipts of the instance with this name. The signer is one for Purpose.
func New(signer jose.DualSigner, gateway identity.Name) *Receipts {
	return &Receipts{signer: signer, gateway: gateway.String()}
}

// statement is what a receipt says.
type statement struct {
	Token      wire.ID        `json:"token"`
	Execution  wire.ID        `json:"execution"`
	Action     string         `json:"action"`
	Target     string         `json:"target"`
	Content    wire.Hash      `json:"content_hash"`
	Parameters wire.Hash      `json:"params"`
	Time       wire.Timestamp `json:"time"`
	Gateway    string         `json:"gateway"`
	Rulebook   string         `json:"rulebook"`
}

// Sign implements execution.Receipts. The hash is that of the statement as it was signed, so it is the same
// whichever keys K18 used.
func (r *Receipts) Sign(ctx context.Context, about execution.Execution) (execution.Receipt, error) {
	declared := about.Declared
	text, err := wire.Canonical(statement{
		Token: declared.Token.ID, Execution: about.ID, Action: declared.Action, Target: declared.Target,
		Content: about.Sent, Parameters: declared.Params, Time: wire.At(about.Started), Gateway: r.gateway,
		Rulebook: about.Rulebook,
	})
	if err != nil {
		return execution.Receipt{}, fmt.Errorf("write a receipt: %w", err)
	}
	if err := Form.CheckDocument(text); err != nil {
		return execution.Receipt{}, fmt.Errorf("a receipt that is none: %w", err)
	}
	signed, err := jose.SignSet(ctx, r.signer, text)
	if err != nil {
		return execution.Receipt{}, fmt.Errorf("sign a receipt: %w", err)
	}
	return execution.Receipt{Signed: signed, Hash: wire.SHA256(text)}, nil
}
