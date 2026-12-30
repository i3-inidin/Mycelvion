// Proof of possession for access tokens (DPoP, RFC 9449): the caller signs method, address and token
// with the key the token is bound to, so a stolen token is useless.

package callctx

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// HeaderProof carries the proof of possession.
const HeaderProof = "DPoP"

const (
	proofType   = "dpop+jwt"
	proofMaxAge = 60 * time.Second
	// maxProofs bounds the memory of seen proofs; more would mean more than a thousand calls a second.
	maxProofs = 100_000
)

// proofClaims is the payload of a proof.
type proofClaims struct {
	ID        wire.ID `json:"jti"`
	Method    string  `json:"htm"`
	Address   string  `json:"htu"`
	IssuedAt  int64   `json:"iat"`
	TokenHash string  `json:"ath,omitzero"`
}

// Authorize adds a token and a new proof for it to a request.
func Authorize(ctx context.Context, request *http.Request, token string, signer *jose.LocalSigner) error {
	payload, err := json.Marshal(proofClaims{
		ID:        wire.NewID(),
		Method:    request.Method,
		Address:   proofAddress(request.URL.Host, request.URL),
		IssuedAt:  time.Now().Unix(),
		TokenHash: tokenHash(token),
	})
	if err != nil {
		return fmt.Errorf("encode proof: %w", err)
	}
	key := signer.Public()
	proof, err := jose.SignCompact(ctx, signer, jose.Header{Type: proofType, Key: &key}, payload)
	if err != nil {
		return fmt.Errorf("sign proof: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set(HeaderProof, proof)
	return nil
}

// verifyProof checks the proof of a request for a token bound to the key with a thumbprint.
func (v *Verifier) verifyProof(request *http.Request, token, thumbprint string) error {
	values := request.Header.Values(HeaderProof)
	if len(values) != 1 {
		return fmt.Errorf("%d proofs of possession: %w", len(values), ErrToken)
	}
	message, err := jose.VerifyCompact(values[0], jose.Expectation{
		Type:       proofType,
		Algorithms: []jose.Algorithm{jose.MLDSA65},
		Key: func(header jose.Header) (jose.PublicKey, error) {
			// The key in the header counts only because the token names its thumbprint.
			if header.Key == nil || header.Key.Thumbprint() != thumbprint {
				return jose.PublicKey{}, fmt.Errorf("proof with another key: %w", jose.ErrKey)
			}
			return *header.Key, nil
		},
	})
	if err != nil {
		return fmt.Errorf("proof of possession: %w: %w", ErrToken, err)
	}
	var proof proofClaims
	if err := json.Unmarshal(message.Payload, &proof); err != nil {
		return fmt.Errorf("proof of possession: %w: %w", ErrToken, err)
	}
	now, issued := v.now(), time.Unix(proof.IssuedAt, 0)
	switch {
	case proof.Method != request.Method || proof.Address != proofAddress(request.Host, request.URL):
		return fmt.Errorf("proof for another request: %w", ErrToken)
	case proof.TokenHash != tokenHash(token):
		return fmt.Errorf("proof for another token: %w", ErrToken)
	case now.Sub(issued) > proofMaxAge || issued.After(now.Add(skew)):
		return fmt.Errorf("proof is not from now: %w", ErrToken)
	case !v.proofs.first(thumbprint+"/"+string(proof.ID), now):
		return fmt.Errorf("proof was used before: %w", ErrToken)
	}
	return nil
}

// proofAddress returns the address a proof names: without query and fragment.
func proofAddress(host string, target *url.URL) string {
	return "https://" + host + target.EscapedPath()
}

// tokenHash returns the hash of a token as a proof carries it.
func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// replays remembers proofs until they are too old to be accepted anyway.
type replays struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

// first reports whether a proof is seen for the first time. When the memory is full, the proof is
// refused, because it could not be told from a repeated one later.
func (r *replays) first(id string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen == nil {
		r.seen = map[string]time.Time{}
	}
	if len(r.seen) >= maxProofs {
		for other, end := range r.seen {
			if end.Before(now) {
				delete(r.seen, other)
			}
		}
	}
	if _, repeated := r.seen[id]; repeated || len(r.seen) >= maxProofs {
		return false
	}
	r.seen[id] = now.Add(proofMaxAge + 2*skew)
	return true
}
