// Package revocations has K19 revoke action tokens because of a halt (K14 LLD 3.6, K19 LLD 5).
package revocations

import (
	"context"
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/deliver"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

//go:embed generated/k19.action-token.v1.json
var contractText []byte

// Contract is the interface of K19.
var Contract = contract.MustLoad(contractText)

// because is the reason that K19 gets for every revocation.
const because = "halt"

// purpose is that of every call, because K14 calls on its own account and not for the person who ordered
// the halt.
const purpose = "system.revocations"

// Provider describes K19 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k19", Address: address, Contract: Contract}
}

// At returns how K14 has a K19 revoke tokens: on its own account, in the run that has caused the halt.
func At(calls *client.Client) deliver.Revoke {
	return func(ctx context.Context, revocation halts.Revocation) error {
		call := callctx.NewCall(purpose)
		call.Run = revocation.Origin.Run
		ctx, cancel := callctx.With(ctx, call)
		defer cancel()
		if revocation.Scope == halts.Token {
			return revokeOne(ctx, calls, revocation.Target)
		}
		_, err := calls.Call(ctx, "revokeBulk", client.Input{Body: struct {
			Scope  halts.Scope `json:"scope"`
			Target string      `json:"target,omitzero"`
			Reason string      `json:"reason"`
		}{revocation.Scope, revocation.Target, because}}, nil)
		return err
	}
}

// revokeOne has a single token revoked. One that K19 does not know cannot be used either.
func revokeOne(ctx context.Context, calls *client.Client, id string) error {
	_, err := calls.Call(ctx, "revoke", client.Input{
		Path: map[string]string{"jti": id}, Body: map[string]string{"reason": because},
	}, nil)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return nil
	}
	return err
}
