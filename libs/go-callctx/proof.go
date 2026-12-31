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
	if err := prove(ctx, request, tokenHash(token), signer); err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	return nil
}

// Prove adds a new proof to a request for a token. The token will be bound to the signer's key.
func Prove(ctx context.Context, request *http.Request, signer *jose.LocalSigner) error {
	return prove(ctx, request, "", signer)
}

// prove signs method, address and token hash of a request.
func prove(ctx context.Context, request *http.Request, tokenHash string, signer *jose.LocalSigner) error {
	payload, err := json.Marshal(proofClaims{
		ID:        wire.NewID(),
		Method:    request.Method,
		Address:   proofAddress(request.URL.Host, request.URL),
		IssuedAt:  time.Now().Unix(),
		TokenHash: tokenHash,
	})
	if err != nil {
		return fmt.Errorf("encode proof: %w", err)
	}
	key := signer.Public()
	proof, err := jose.SignCompact(ctx, signer, jose.Header{Type: proofType, Key: &key}, payload)
	if err != nil {
		return fmt.Errorf("sign proof: %w", err)
	}
	request.Header.Set(HeaderProof, proof)
	return nil
}

// Proofs checks proofs of possession and accepts each one once.
type Proofs struct {
	seen replays
}

// Key checks the proof of a request for a token and returns the key it was made with. K02 binds the
// token to this key.
func (p *Proofs) Key(request *http.Request, now time.Time) (jose.PublicKey, error) {
	var key jose.PublicKey
	err := p.check(request, "", now, func(offered jose.PublicKey) bool {
		key = offered
		return true
	})
	return key, err
}

// verify checks the proof of a request for a token bound to the key with a thumbprint.
func (p *Proofs) verify(request *http.Request, token, thumbprint string, now time.Time) error {
	return p.check(request, tokenHash(token), now, func(offered jose.PublicKey) bool {
		return offered.Thumbprint() == thumbprint
	})
}

// check checks form, signature, request, age and first use of a proof. The key travels in the proof
// itself, so it counts only when accept says so.
func (p *Proofs) check(
	request *http.Request, tokenHash string, now time.Time, accept func(offered jose.PublicKey) bool,
) error {
	values := request.Header.Values(HeaderProof)
	if len(values) != 1 {
		return fmt.Errorf("%d proofs of possession: %w", len(values), ErrToken)
	}
	message, err := jose.VerifyCompact(values[0], jose.Expectation{
		Type:       proofType,
		Algorithms: []jose.Algorithm{jose.MLDSA65},
		Key: func(header jose.Header) (jose.PublicKey, error) {
			if header.Key == nil || !accept(*header.Key) {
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
	issued := time.Unix(proof.IssuedAt, 0)
	switch {
	case proof.Method != request.Method || proof.Address != proofAddress(request.Host, request.URL):
		return fmt.Errorf("proof for another request: %w", ErrToken)
	case proof.TokenHash != tokenHash:
		return fmt.Errorf("proof for another token: %w", ErrToken)
	case now.Sub(issued) > proofMaxAge || issued.After(now.Add(skew)):
		return fmt.Errorf("proof is not from now: %w", ErrToken)
	case !p.seen.first(message.Key.Thumbprint()+"/"+string(proof.ID), now):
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
