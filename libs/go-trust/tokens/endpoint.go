// The token endpoint of K02, which gives a token only to somebody who holds the key it is bound to.

package tokens

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

// Endpoint is the token endpoint of K02. Most components need only a Source; K01 asks in more ways.
type Endpoint struct {
	// Calls is a client for Provider at the same address, without a source of tokens itself.
	Calls *client.Client
	// Address is that of K02 inside the platform.
	Address string
}

// Ask sends a form with a proof of possession of a key (RFC 9449) and reads the answer. The new token
// is bound to this key.
func (e Endpoint) Ask(ctx context.Context, key *jose.LocalSigner, form url.Values, answer any) error {
	operation, found := Contract.Operation("token")
	if !found {
		return errors.New("k02.identity.v1 has no token endpoint")
	}
	proof, err := http.NewRequestWithContext(ctx, operation.Method, e.Address+operation.Path, http.NoBody)
	if err != nil {
		return fmt.Errorf("address of the token endpoint: %w", err)
	}
	if err := callctx.Prove(ctx, proof, key); err != nil {
		return fmt.Errorf("proof for the token endpoint: %w", err)
	}
	_, err = e.Calls.Call(ctx, "token", client.Input{
		Header: http.Header{http.CanonicalHeaderKey(callctx.HeaderProof): {proof.Header.Get(callctx.HeaderProof)}},
		Raw:    []byte(form.Encode()), MediaType: formType,
	}, answer)
	return err
}

// Refusal returns the code with which K02 has refused a request in the form of OAuth (RFC 6749, 5.2),
// e.g. invalid_grant, or nothing when an error has another reason.
func Refusal(err error) string {
	var answer *client.Declared
	if !errors.As(err, &answer) {
		return ""
	}
	var refusal struct {
		Code string `json:"error"`
	}
	if json.Unmarshal(answer.Body, &refusal) != nil {
		return ""
	}
	return refusal.Code
}
