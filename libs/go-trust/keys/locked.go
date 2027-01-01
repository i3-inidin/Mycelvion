// What became of the keys of a purpose: which ones are locked, and whether K18 has made a signature with one of them
// (K18 LLD 4.7).

package keys

import (
	"context"
	"encoding/json/jsontext"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Past returns what K18 says about the locked keys of a purpose. The key rule of the purpose has to say `confirm`, and
// only the component that signs with it gets an answer. K18 answers also as long as the purpose is halted.
func (s *Service) Past(purpose string) jose.Past {
	return past{s, purpose}
}

// past implements jose.Past.
type past struct {
	service *Service
	purpose string
}

// LockedKeys implements jose.Past.
func (p past) LockedKeys(ctx context.Context) ([]jose.LockedKey, error) {
	ctx, cancel := account(ctx, p.purpose)
	defer cancel()
	var answer struct {
		Locked []struct {
			Key jsontext.Value `json:"key"`
			At  wire.Timestamp `json:"locked_at"`
		} `json:"locked"`
	}
	input := client.Input{Path: map[string]string{"purpose": p.purpose}}
	if _, err := p.service.calls.Call(ctx, "getLockedKeys", input, &answer); err != nil {
		return nil, err
	}
	locked := make([]jose.LockedKey, len(answer.Locked))
	for index, each := range answer.Locked {
		if err := locked[index].UnmarshalJSON(each.Key); err != nil {
			return nil, p.service.unusable(fmt.Errorf("locked keys of %s: %w", p.purpose, err))
		}
		locked[index].Active, locked[index].At = false, each.At.Time
	}
	return locked, nil
}

// claimed is a signature in the form of the contract. K18 gets hashes only.
type claimed struct {
	Key       string    `json:"key"`
	Input     wire.Hash `json:"input"`
	Signature wire.Hash `json:"signature"`
}

// Confirm implements jose.Past.
func (p past) Confirm(ctx context.Context, claims []jose.Claim) (jose.Confirmation, error) {
	body := struct {
		Purpose    string    `json:"purpose"`
		Signatures []claimed `json:"signatures"`
	}{Purpose: p.purpose}
	for _, claim := range claims {
		input, err := inputOf(claim)
		if err != nil {
			return jose.Confirmation{}, p.service.defect(err)
		}
		body.Signatures = append(body.Signatures, claimed{claim.Key.KeyID, input, wire.SHA256(claim.Signature)})
	}
	ctx, cancel := account(ctx, p.purpose)
	defer cancel()
	var answer struct {
		Result  string         `json:"result"`
		Time    wire.Timestamp `json:"time"`
		Journal struct {
			Instance string    `json:"instance"`
			Sequence uint64    `json:"sequence"`
			Hash     wire.Hash `json:"hash"`
		} `json:"journal"`
	}
	if _, err := p.service.calls.Call(ctx, "confirmSignatures", client.Input{Body: body}, &answer); err != nil {
		return jose.Confirmation{}, err
	}
	switch {
	case answer.Result == "not_found":
		return jose.Confirmation{}, fmt.Errorf("%s: %w", p.purpose, jose.ErrUnconfirmed)
	case answer.Result != "made" || answer.Time.IsZero() || answer.Journal.Hash == "":
		return jose.Confirmation{}, p.service.unusable(
			fmt.Errorf("signatures of %s: the result is %.20q without a place in the journal", p.purpose, answer.Result))
	}
	return jose.Confirmation{
		At: answer.Time.Time, Instance: answer.Journal.Instance, Sequence: answer.Journal.Sequence,
		Hash: string(answer.Journal.Hash),
	}, nil
}

// inputOf returns what the journal keeps of the message of a signature: the hash of what K18 got to sign. For ES256
// that is the hash that was signed.
func inputOf(claim jose.Claim) (wire.Hash, error) {
	switch claim.Key.Algorithm {
	case jose.EdDSA, jose.ES256:
		return wire.SHA256(claim.Message), nil
	default:
		mu, err := jose.ExternalMu(claim.Key, claim.Message)
		if err != nil {
			return "", err
		}
		return wire.SHA256(mu), nil
	}
}
