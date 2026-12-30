// Package signatures signs the policy sets that come into force and checks them when they are loaded
// (K03 LLD 5.2). The keys are in K18.
package signatures

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
)

// purpose is what the keys are for (K18 LLD 3). Every signature is made twice: Ed25519 and ML-DSA-65.
const purpose = "k03.policy"

// Signer implements lifecycle.Signer.
type Signer struct {
	Keys *keys.Service
}

// Sign returns the signature of a statement as JSON, without the statement in it.
func (s Signer) Sign(ctx context.Context, statement []byte) (jsontext.Value, error) {
	signature, err := jose.SignSet(ctx, s.Keys.DualSigner(purpose), statement)
	if err != nil {
		return nil, err
	}
	return json.Marshal(signature.Detach())
}

// Verify returns an error unless both keys of K03 have signed the statement.
func (s Signer) Verify(ctx context.Context, statement []byte, signature jsontext.Value) error {
	set, err := jose.ParseSignatureSet(signature)
	if err != nil {
		return err
	}
	known, err := s.Keys.KeySet(ctx, purpose)
	if err != nil {
		return err
	}
	_, err = set.Verify(statement, jose.KeysOf(known, purpose))
	return err
}
