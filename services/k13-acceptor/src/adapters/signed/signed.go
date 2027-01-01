// Package signed asks k13-checkpoint for the checkpoint that was signed last (k13.checkpoints.v1). It
// believes only what the two signatures of its note cover, so nobody can replace the log and the store of
// the checkpoints together without the keys in K18 (K13 LLD 4.1). When a key of the checkpoint is locked, somebody else
// may have it, so K18 has to say as well that it has made the signatures.
package signed

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

const (
	// purpose is that of the call, signing that of the keys in K18.
	purpose, signing = "system.checkpoint", "k13.checkpoint"
	// timeout bounds the call. The chain asks again a moment later.
	timeout = 3 * time.Second
)

//go:embed generated/k13.checkpoints.v1.json
var contractText []byte

// Contract is the interface of k13-checkpoint.
var Contract = contract.MustLoad(contractText)

// Provider describes k13-checkpoint for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k13-checkpoint", Address: address, Contract: Contract, Failure: "halted.log", Timeout: timeout,
	}
}

// Checkpoints are those of one installation. They implement chain.Checkpoints.
type Checkpoints struct {
	installation string
	calls        *client.Client
	keys         *keys.Service
}

// New returns the checkpoints behind a client of k13-checkpoint; the keys are those of K18.
func New(installation string, calls *client.Client, service *keys.Service) Checkpoints {
	return Checkpoints{installation, calls, service}
}

// Latest implements chain.Checkpoints.
func (c Checkpoints) Latest(ctx context.Context, among chain.Which) (chain.Signed, error) {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(purpose))
	defer cancel()
	var last struct {
		Note  string `json:"note"`
		Epoch uint64 `json:"epoch"`
	}
	_, err := c.calls.Call(ctx, "latestCheckpoint", client.Input{Query: queryOf(among)}, &last)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return chain.Signed{}, chain.ErrUnsigned
	}
	if err != nil {
		return chain.Signed{}, err
	}
	origin, past := checkpoint.Origin(c.installation, last.Epoch), c.keys.Past(signing)
	said, err := checkpoint.OpenPast(ctx, c.keys.Published(signing), past, []byte(last.Note), origin)
	if err != nil {
		return chain.Signed{}, judged(err)
	}
	if among.Epoch > 0 && last.Epoch != among.Epoch || among.Within > 0 && said.Size > among.Within {
		return chain.Signed{}, fmt.Errorf("k13-checkpoint has answered with the tree of %d entries of epoch %d, "+
			"which nobody has asked for", said.Size, last.Epoch)
	}
	found := chain.Signed{Epoch: last.Epoch, Size: said.Size, Root: said.Root}
	if len(said.Locked) == 0 {
		return found, nil
	}
	_, err = said.Confirm(ctx, past)
	switch {
	case errors.Is(err, jose.ErrUnconfirmed):
		return found, judged(err)
	case err != nil:
		return chain.Signed{}, judged(err)
	}
	return found, nil
}

// judged returns what the chain makes of an error about the signatures of a checkpoint.
func judged(err error) error {
	switch {
	case errors.Is(err, checkpoint.ErrInvalid):
		return fmt.Errorf("%w: the last checkpoint: %w", chain.ErrContradiction, err)
	case errors.Is(err, jose.ErrUnconfirmed):
		return fmt.Errorf("%w: %w", chain.ErrUnrecorded, err)
	default:
		return fmt.Errorf("check the last checkpoint: %w", err)
	}
}

// queryOf returns the parameters that leave out all other checkpoints.
func queryOf(among chain.Which) url.Values {
	query := url.Values{}
	if among.Epoch > 0 {
		query.Set("epoch", strconv.FormatUint(among.Epoch, 10))
	}
	if among.Within > 0 {
		query.Set("within", strconv.FormatUint(among.Within, 10))
	}
	if among.Stamped {
		query.Set("stamped", "true")
	}
	return query
}
